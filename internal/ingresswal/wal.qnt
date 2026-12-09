// Formal model of internal/ingresswal (wal.go + window.go).
// Verifies per-entry segment rotation, staged partial-write truncation,
// two-phase crash-safe completion markers, generation-scoped retirement,
// capacity accounting, and strictly monotonic oldest-first sequence ordering.
module ingresswal {
  pure val IDS = Set("a", "b", "c")
  pure val SIZES = Set(1, 2)
  pure val BODIES = Set(1, 2)
  pure val MAX_ENTRIES = 2
  pure val MAX_BYTES = 3

  type Entry = { seq: int, sz: int, body: int, durable: bool, uid: int }
  type Marker = { mseq: int, entrySeq: int, synced: bool }
  type Disk = { entries: str -> Entry, markers: str -> Marker, stages: int }
  type StoreMem = {
    pending: str -> Entry, completed: str -> Marker, prepared: str -> int,
    orphanStages: int, orphanBytes: int, bytes: int, nextEntry: int, nextMarker: int,
  }
  type History = {
    nextUID: int, acked: Set[int], retired: Set[int], lastReplayedSeqs: List[int],
    prevNextEntry: int, lastWasCrash: bool, duplicateHandlerCall: bool,
  }

  var disk: Disk
  var mem: StoreMem
  var hist: History

  pure def dropKey(m: str -> a, k: str): str -> a = m.keys().exclude(Set(k)).mapBy(x => m.get(x))
  pure def maxInt(s: Set[int]): int = s.fold(0, (acc, x) => if (x > acc) x else acc)
  pure def sumBytes(p: str -> Entry): int = p.keys().fold(0, (acc, id) => acc + p.get(id).sz)
  pure def sortAsc(s: Set[int]): List[int] =
    s.fold(List(), (acc, v) => acc.select(y => y < v).append(v).concat(acc.select(y => y >= v)))
  pure def isStrictlyAsc(xs: List[int]): bool =
    xs.indices().forall(i => xs.indices().forall(j => i >= j or xs[i] < xs[j]))

  pure def cleanOrphans(d: Disk, m: StoreMem): { d: Disk, m: StoreMem } = {
    d: { ...d, stages: if (d.stages >= m.orphanStages) d.stages - m.orphanStages else 0 },
    m: { ...m, orphanStages: 0, orphanBytes: 0 },
  }

  // Cleanup one completion marker, matching cleanupCompletionLocked in wal.go.
  pure def cleanOneCompletion(d: Disk, m: StoreMem, id: str): { d: Disk, m: StoreMem } =
    if (not(id.in(m.completed.keys()))) { d: d, m: m }
    else {
      val hit = id.in(m.pending.keys()) and m.pending.get(id).seq == m.completed.get(id).entrySeq
      {
        d: { ...d, entries: if (hit) dropKey(d.entries, id) else d.entries, markers: dropKey(d.markers, id) },
        m: {
          ...m, pending: if (hit) dropKey(m.pending, id) else m.pending,
          bytes: if (hit) m.bytes - m.pending.get(id).sz else m.bytes, completed: dropKey(m.completed, id),
        },
      }
    }

  action init = all {
    disk' = { entries: Map(), markers: Map(), stages: 0 },
    mem' = { pending: Map(), completed: Map(), prepared: Map(), orphanStages: 0, orphanBytes: 0, bytes: 0, nextEntry: 0, nextMarker: 0 },
    hist' = { nextUID: 0, acked: Set(), retired: Set(), lastReplayedSeqs: List(), prevNextEntry: 0, lastWasCrash: false, duplicateHandlerCall: false },
  }

  // Append succeeding cleanly, or idempotently promoting an existing pending ID.
  action appendClean(id: str, sz: int, body: int): bool = {
    val c0 = cleanOrphans(disk, mem)
    val c1 = cleanOneCompletion(c0.d, c0.m, id)
    if (id.in(c1.m.pending.keys())) {
      val ex = c1.m.pending.get(id)
      all {
        ex.sz == sz and ex.body == body,
        disk' = { ...c1.d, entries: c1.d.entries.put(id, { ...c1.d.entries.get(id), durable: true }) },
        mem' = { ...c1.m, pending: c1.m.pending.put(id, { ...ex, durable: true }) },
        hist' = { ...hist, acked: hist.acked.union(Set(ex.uid)), prevNextEntry: mem.nextEntry, lastWasCrash: false },
      }
    } else {
      val seq = c1.m.nextEntry + 1
      val uid = hist.nextUID + 1
      val e = { seq: seq, sz: sz, body: body, durable: true, uid: uid }
      all {
        c1.m.pending.keys().size() < MAX_ENTRIES, sz <= MAX_BYTES - c1.m.bytes - c1.m.orphanBytes,
        disk' = { ...c1.d, entries: c1.d.entries.put(id, e) },
        mem' = { ...c1.m, pending: c1.m.pending.put(id, e), bytes: c1.m.bytes + sz, nextEntry: seq },
        hist' = { ...hist, nextUID: uid, acked: hist.acked.union(Set(uid)), prevNextEntry: mem.nextEntry, lastWasCrash: false },
      }
    }
  }

  // Append failing before linkat publish: partial staging file is truncated or tracked as orphan.
  action appendPartialWriteFail(sz: int, keepOrphan: bool): bool = {
    val c0 = cleanOrphans(disk, mem)
    all {
      c0.m.pending.keys().size() < MAX_ENTRIES, sz <= MAX_BYTES - c0.m.bytes - c0.m.orphanBytes,
      disk' = { ...c0.d, stages: if (keepOrphan) c0.d.stages + 1 else c0.d.stages },
      mem' = { ...c0.m, orphanStages: if (keepOrphan) c0.m.orphanStages + 1 else c0.m.orphanStages, orphanBytes: if (keepOrphan) c0.m.orphanBytes + sz else c0.m.orphanBytes },
      hist' = { ...hist, prevNextEntry: mem.nextEntry, lastWasCrash: false },
    }
  }

  // Append failing after linkat publish (syncDir or stage unlink failed): landed=true, durable=false, unacked.
  action appendAmbiguousPublish(id: str, sz: int, body: int, orphanStage: bool): bool = {
    val c0 = cleanOrphans(disk, mem)
    val c1 = cleanOneCompletion(c0.d, c0.m, id)
    val seq = c1.m.nextEntry + 1
    val uid = hist.nextUID + 1
    val e = { seq: seq, sz: sz, body: body, durable: false, uid: uid }
    all {
      not(id.in(c1.m.pending.keys())), c1.m.pending.keys().size() < MAX_ENTRIES, sz <= MAX_BYTES - c1.m.bytes - c1.m.orphanBytes,
      disk' = { ...c1.d, entries: c1.d.entries.put(id, e), stages: if (orphanStage) c1.d.stages + 1 else c1.d.stages },
      mem' = { ...c1.m, pending: c1.m.pending.put(id, e), orphanStages: if (orphanStage) c1.m.orphanStages + 1 else c1.m.orphanStages, bytes: c1.m.bytes + sz, nextEntry: seq },
      hist' = { ...hist, nextUID: uid, prevNextEntry: mem.nextEntry, lastWasCrash: false },
    }
  }

  // Commit: clean completion, crash after marker publish, or crash after entry unlink.
  action commitEntry(id: str, mode: str): bool = {
    val c0 = cleanOrphans(disk, mem)
    all {
      id.in(c0.m.pending.keys()), not(id.in(c0.m.completed.keys())),
      val e = c0.m.pending.get(id)
      val mseq = c0.m.nextMarker + 1
      val mk = { mseq: mseq, entrySeq: e.seq, synced: true }
      val dS = { ...c0.d, entries: c0.d.entries.put(id, { ...c0.d.entries.get(id), durable: true }) }
      val mS = { ...c0.m, pending: c0.m.pending.put(id, { ...e, durable: true }), nextMarker: mseq }
      all {
        if (mode == "clean") all { disk' = { ...dS, entries: dropKey(dS.entries, id) }, mem' = { ...mS, pending: dropKey(mS.pending, id), bytes: mS.bytes - e.sz } }
        else if (mode == "afterMarker") all { disk' = { ...dS, markers: dS.markers.put(id, mk) }, mem' = { ...mS, completed: mS.completed.put(id, mk) } }
        else all { disk' = { ...dS, entries: dropKey(dS.entries, id), markers: dS.markers.put(id, mk) }, mem' = { ...mS, pending: dropKey(mS.pending, id), bytes: mS.bytes - e.sz, completed: mS.completed.put(id, mk) } },
        hist' = { ...hist, retired: hist.retired.union(Set(e.uid)), prevNextEntry: mem.nextEntry, lastWasCrash: false },
      }
    }
  }

  // PrepareWindow registration and generation-scoped CommitPrepared (window.go).
  action prepareEntry(id: str): bool = all {
    id.in(mem.pending.keys()), not(id.in(mem.completed.keys())), mem.pending.get(id).durable,
    disk' = disk, mem' = { ...mem, prepared: mem.prepared.put(id, mem.pending.get(id).seq) },
    hist' = { ...hist, prevNextEntry: mem.nextEntry, lastWasCrash: false },
  }

  action commitPrepared(id: str): bool = all {
    id.in(mem.prepared.keys()),
    val c0 = cleanOrphans(disk, mem)
    val hit = id.in(c0.m.pending.keys()) and c0.m.pending.get(id).seq == mem.prepared.get(id)
    if (hit) {
      val e = c0.m.pending.get(id)
      all {
        disk' = { ...c0.d, entries: dropKey(c0.d.entries, id), markers: dropKey(c0.d.markers, id) },
        mem' = { ...c0.m, pending: dropKey(c0.m.pending, id), completed: dropKey(c0.m.completed, id), bytes: c0.m.bytes - e.sz, nextMarker: c0.m.nextMarker + 1, prepared: dropKey(c0.m.prepared, id) },
        hist' = { ...hist, retired: hist.retired.union(Set(e.uid)), prevNextEntry: mem.nextEntry, lastWasCrash: false },
      }
    } else all { disk' = c0.d, mem' = { ...c0.m, prepared: dropKey(c0.m.prepared, id) }, hist' = { ...hist, prevNextEntry: mem.nextEntry, lastWasCrash: false } }
  }

  // Replay: drain completion markers without invoking handler, then replay durable entries oldest-first.
  action replay(limit: int): bool = {
    val c0 = cleanOrphans(disk, mem)
    val cl = c0.m.completed.keys().fold(c0, (acc, id) => cleanOneCompletion(acc.d, acc.m, id))
    val elig = cl.m.pending.keys().filter(id => cl.m.pending.get(id).durable)
    val seqs = sortAsc(elig.map(id => cl.m.pending.get(id).seq))
    val delSeqs = seqs.slice(0, if (limit < seqs.length()) limit else seqs.length())
    val delSet = delSeqs.indices().map(i => delSeqs[i])
    val delIDs = elig.filter(id => cl.m.pending.get(id).seq.in(delSet))
    val delUIDs = delIDs.map(id => cl.m.pending.get(id).uid)
    val freed = delIDs.fold(0, (acc, id) => acc + cl.m.pending.get(id).sz)
    all {
      disk' = { ...cl.d, entries: cl.d.entries.keys().exclude(delIDs).mapBy(x => cl.d.entries.get(x)) },
      mem' = { ...cl.m, pending: cl.m.pending.keys().exclude(delIDs).mapBy(x => cl.m.pending.get(x)), bytes: cl.m.bytes - freed, nextMarker: cl.m.nextMarker + delIDs.size() },
      hist' = { ...hist, retired: hist.retired.union(delUIDs), lastReplayedSeqs: delSeqs, prevNextEntry: mem.nextEntry, lastWasCrash: false, duplicateHandlerCall: hist.duplicateHandlerCall or delUIDs.exists(u => u.in(hist.retired)) },
    }
  }

  // Crash + New() -> sweepStages() -> load() -> recovery syncAndRevalidate() barrier.
  action crashAndRecover(dropUnsynced: bool): bool = {
    val keptE = disk.entries.keys().filter(id => not(dropUnsynced) or disk.entries.get(id).durable)
    val keptM = disk.markers.keys().filter(id => not(dropUnsynced) or disk.markers.get(id).synced)
    val hasState = keptE.size() > 0 or keptM.size() > 0
    val recE = keptE.mapBy(id => { ...disk.entries.get(id), durable: hasState })
    val recM = keptM.mapBy(id => { ...disk.markers.get(id), synced: true })
    all {
      disk' = { entries: recE, markers: recM, stages: 0 },
      mem' = { pending: recE, completed: recM, prepared: Map(), orphanStages: 0, orphanBytes: 0, bytes: sumBytes(recE), nextEntry: maxInt(keptE.map(id => recE.get(id).seq).union(keptM.map(id => recM.get(id).entrySeq))), nextMarker: maxInt(keptM.map(id => recM.get(id).mseq)) },
      hist' = { ...hist, prevNextEntry: mem.nextEntry, lastWasCrash: true },
    }
  }

  action step = any {
    nondet id = IDS.oneOf() nondet sz = SIZES.oneOf() nondet b = BODIES.oneOf() appendClean(id, sz, b),
    nondet sz = SIZES.oneOf() nondet keep = Set(true, false).oneOf() appendPartialWriteFail(sz, keep),
    nondet id = IDS.oneOf() nondet sz = SIZES.oneOf() nondet b = BODIES.oneOf() nondet o = Set(true, false).oneOf() appendAmbiguousPublish(id, sz, b, o),
    nondet id = IDS.oneOf() nondet mode = Set("clean", "afterMarker", "afterUnlink").oneOf() commitEntry(id, mode),
    nondet id = IDS.oneOf() prepareEntry(id),
    nondet id = IDS.oneOf() commitPrepared(id),
    nondet lim = Set(0, 1, 2).oneOf() replay(lim),
    nondet drop = Set(true, false).oneOf() crashAndRecover(drop),
  }

  val invMonotonicSequenceOrdering = {
    val p = mem.pending.keys()
    p.forall(id => mem.pending.get(id).seq > 0 and mem.pending.get(id).seq <= mem.nextEntry) and
    p.forall(a => p.forall(b => a == b or mem.pending.get(a).seq != mem.pending.get(b).seq)) and
    (hist.lastWasCrash or mem.nextEntry >= hist.prevNextEntry) and isStrictlyAsc(hist.lastReplayedSeqs)
  }
  val invUniqueMarkerSequences = {
    val m = mem.completed.keys()
    m.forall(id => mem.completed.get(id).mseq > 0 and mem.completed.get(id).mseq <= mem.nextMarker and mem.completed.get(id).entrySeq > 0 and mem.completed.get(id).entrySeq <= mem.nextEntry) and
    m.forall(a => m.forall(b => a == b or mem.completed.get(a).mseq != mem.completed.get(b).mseq))
  }
  val invCapacityBounds =
    mem.pending.keys().size() <= MAX_ENTRIES and mem.bytes >= 0 and mem.orphanBytes >= 0 and
    mem.bytes + mem.orphanBytes <= MAX_BYTES and mem.bytes == sumBytes(mem.pending)
  val invDiskMemoryCoherent = mem.pending == disk.entries and mem.completed == disk.markers
  val invAckedDurability = hist.acked.exclude(hist.retired).forall(u =>
    mem.pending.keys().exists(id => mem.pending.get(id).uid == u and mem.pending.get(id).durable and disk.entries.get(id).durable))
  val invCrashRecoverySafety =
    not(hist.duplicateHandlerCall) and (not(hist.lastWasCrash) or (
      disk.stages == 0 and mem.orphanStages == 0 and mem.orphanBytes == 0 and
      mem.prepared.keys().size() == 0 and mem.pending.keys().forall(id => mem.pending.get(id).durable)))
  val safetyInvariants =
    invMonotonicSequenceOrdering and invUniqueMarkerSequences and invCapacityBounds and
    invDiskMemoryCoherent and invAckedDurability and invCrashRecoverySafety

  run partialWriteAndCrashRecoveryTest = init.then(appendClean("a", 1, 1)).then(appendPartialWriteFail(2, true))
    .then(appendAmbiguousPublish("b", 1, 2, true)).then(crashAndRecover(true))
    .then(all { assert(safetyInvariants and disk.stages == 0 and mem.pending.keys() == Set("a")), replay(2) })
    .then(all { assert(safetyInvariants and hist.lastReplayedSeqs == List(1) and mem.pending.keys() == Set()), crashAndRecover(false) })
  run ambiguousCommitAndReplayOrderTest = init.then(appendClean("a", 1, 1)).then(appendClean("b", 1, 2))
    .then(commitEntry("a", "afterMarker")).then(crashAndRecover(false)).then(replay(2))
    .then(all { assert(safetyInvariants and not(hist.duplicateHandlerCall) and hist.lastReplayedSeqs == List(2)), crashAndRecover(false) })
  run stalePreparedGenIsolationTest = init.then(appendClean("a", 1, 1)).then(prepareEntry("a")).then(commitEntry("a", "clean"))
    .then(appendClean("a", 1, 2)).then(commitPrepared("a"))
    .then(all { assert(safetyInvariants and mem.pending.keys() == Set("a") and mem.pending.get("a").seq == 2), replay(2) })
  run survivingMarkerPreservesNextEntryTest = init.then(appendClean("a", 1, 1)).then(commitEntry("a", "afterUnlink")).then(crashAndRecover(false))
    .then(all { assert(safetyInvariants and mem.pending.keys() == Set() and mem.nextEntry == 1), appendClean("b", 1, 2) })
    .then(all { assert(safetyInvariants and mem.pending.get("b").seq == 2), appendClean("a", 1, 1) })
    .then(all { assert(safetyInvariants and mem.completed.keys() == Set() and mem.pending.get("a").seq == 3), replay(2) })
    .then(all { assert(safetyInvariants and hist.lastReplayedSeqs == List(2, 3)), crashAndRecover(false) })
}
