package ingresswal

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func seedEnvelope(t testing.TB, tailnet, source, signal string, body []byte) Envelope {
	t.Helper()
	id, err := NewID(tailnet, source, signal, body)
	if err != nil {
		t.Fatalf("NewID: %v", err)
	}
	return Envelope{
		ID:       id,
		Tailnet:  tailnet,
		Source:   source,
		Signal:   signal,
		Accepted: time.Date(2026, 4, 10, 12, 0, 0, 123456789, time.UTC),
		Body:     body,
	}
}

// FuzzDecodeRecord exercises the binary framing, checksum verification, JSON
// envelope decoding, and streaming canonical scanner on arbitrary bytes.
func FuzzDecodeRecord(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte(recordMagic))
	f.Add([]byte("TS2WAL01\x02\x00\x00\x00\x00\x00\x00\x00\x02{}"))

	for _, body := range [][]byte{
		{},
		[]byte(`{"event":"flow"}`),
		bytes.Repeat([]byte{0x00, 0xff, '\n', '"', '\\'}, 128),
	} {
		env := seedEnvelope(f, "example-tailnet", "stream", "flow", body)
		encoded, err := encodeRecord(env, 1)
		if err != nil {
			f.Fatalf("encodeRecord seed: %v", err)
		}
		f.Add(encoded)
		env.Link = ReceiptLink{0: 1, 16: 2, 24: 1}
		linked, err := encodeRecord(env, 1)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(linked)
		// Truncated and bit-flipped variants.
		f.Add(encoded[:len(encoded)-1])
		flipped := bytes.Clone(encoded)
		flipped[len(flipped)-1] ^= 0x01
		f.Add(flipped)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		rec, decodeErr := decodeRecord(data)
		meta, _, scanOK := scanCanonicalRecord(
			bytes.NewReader(data),
			int64(len(data)),
			int64(len(data))+1024,
			nil,
			false,
		)

		// Invariant 1: scanCanonicalRecord must never accept input that decodeRecord rejects.
		if decodeErr != nil {
			if scanOK {
				t.Fatalf("scanCanonicalRecord accepted input rejected by decodeRecord (%v)", decodeErr)
			}
			return
		}

		// Invariant 2: if scanCanonicalRecord accepted it, every metadata field must match decodeRecord.
		if scanOK {
			if meta.Sequence != rec.Sequence ||
				meta.ID != rec.Envelope.ID ||
				meta.Tailnet != rec.Envelope.Tailnet ||
				meta.Source != rec.Envelope.Source ||
				meta.Signal != rec.Envelope.Signal ||
				!meta.Accepted.Equal(rec.Envelope.Accepted) ||
				meta.EncodedBytes != int64(len(data)) {
				t.Fatalf("scanCanonicalRecord meta %+v disagreed with decodeRecord %+v", meta, rec)
			}
		}

		// Invariant 3: any accepted record re-encodes canonically and round-trips through both paths.
		reencoded, err := encodeRecord(rec.Envelope, rec.Sequence)
		if err != nil {
			t.Fatalf("re-encode decoded record: %v", err)
		}
		roundTrip, err := decodeRecord(reencoded)
		if err != nil {
			t.Fatalf("decode re-encoded record: %v", err)
		}
		if roundTrip.Sequence != rec.Sequence ||
			roundTrip.Envelope.ID != rec.Envelope.ID ||
			roundTrip.Envelope.Link != rec.Envelope.Link ||
			roundTrip.Envelope.Tailnet != rec.Envelope.Tailnet ||
			roundTrip.Envelope.Source != rec.Envelope.Source ||
			roundTrip.Envelope.Signal != rec.Envelope.Signal ||
			!roundTrip.Envelope.Accepted.Equal(rec.Envelope.Accepted) ||
			!bytes.Equal(roundTrip.Envelope.Body, rec.Envelope.Body) {
			t.Fatalf("round-trip mismatch: got %+v, want %+v", roundTrip, rec)
		}

		// Canonical ASCII fields must always be accepted by scanCanonicalRecord on re-encoded output.
		if isPrintableASCIIWithoutBackslash(rec.Envelope.Tailnet) &&
			isPrintableASCIIWithoutBackslash(rec.Envelope.Source) &&
			isPrintableASCIIWithoutBackslash(rec.Envelope.Signal) {
			cmeta, bodyEqual, ok := scanCanonicalRecord(
				bytes.NewReader(reencoded),
				int64(len(reencoded)),
				int64(len(reencoded)),
				rec.Envelope.Body,
				true,
			)
			if !ok || !bodyEqual || cmeta.Sequence != rec.Sequence || cmeta.ID != rec.Envelope.ID {
				t.Fatalf("scanCanonicalRecord failed on canonical re-encoded record: ok=%v bodyEqual=%v meta=%+v", ok, bodyEqual, cmeta)
			}
		}
	})
}

func isPrintableASCIIWithoutBackslash(s string) bool {
	for i := range len(s) {
		b := s[i]
		if b < 0x20 || b > 0x7e || b == '\\' || b == '"' {
			return false
		}
	}
	return true
}

// FuzzParseNames exercises entry, completion-marker, and staging filename
// parsers and asserts canonical bijection and namespace disjointness.
func FuzzParseNames(f *testing.F) {
	id, err := NewID("example-tailnet", "stream", "flow", []byte("payload"))
	if err != nil {
		f.Fatalf("NewID: %v", err)
	}
	f.Add("")
	f.Add(entryName(1, id))
	f.Add(markerName(1, id))
	f.Add(appendStagePrefix + strings.Repeat("a", stageRandomBytes*2) + stageSuffix)
	f.Add(doneStagePrefix + strings.Repeat("0", stageRandomBytes*2) + stageSuffix)
	f.Add(strings.ToUpper(entryName(1, id)))
	f.Add("00000000000000000000-" + id + entrySuffix)

	f.Fuzz(func(t *testing.T, name string) {
		eSeq, eID, isEntry := parseEntryName(name)
		mSeq, mID, isMarker := parseMarkerName(name)
		isStage := validStageName(name)

		matches := 0
		if isEntry {
			matches++
			if entryName(eSeq, eID) != name {
				t.Fatalf("parseEntryName(%q) -> (%d, %q) does not round-trip (%q)", name, eSeq, eID, entryName(eSeq, eID))
			}
		}
		if isMarker {
			matches++
			if markerName(mSeq, mID) != name {
				t.Fatalf("parseMarkerName(%q) -> (%d, %q) does not round-trip (%q)", name, mSeq, mID, markerName(mSeq, mID))
			}
		}
		if isStage {
			matches++
			if !inStageNamespace(name) {
				t.Fatalf("validStageName(%q) is true but inStageNamespace is false", name)
			}
		}
		if matches > 1 {
			t.Fatalf("filename %q matched multiple WAL namespaces (entry=%v marker=%v stage=%v)", name, isEntry, isMarker, isStage)
		}
	})
}
