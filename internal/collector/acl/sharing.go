package acl

import (
	"crypto/sha256"
	"encoding/json"
	"strings"

	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

// Keep only the previous set of peer fingerprints in process. An alias
// rename keeps the relationship, while reusing an alias for a different
// externalID removes one peer and adds another.
type peers map[[sha256.Size]byte]bool

type externalTailnet struct {
	ID string `json:"externalID"`
}

func (c *Collector) emitSharing(top map[string]json.RawMessage) {
	if top == nil {
		return
	}
	var definitions map[string]externalTailnet
	if raw, ok := top["externalTailnets"]; ok {
		if json.Unmarshal(raw, &definitions) != nil || definitions == nil {
			return
		}
	}
	current := make(peers, len(definitions))
	for _, definition := range definitions {
		if definition.ID == "" {
			return
		}
		current[sha256.Sum256([]byte(definition.ID))] = true
	}
	var grants []struct {
		Src []string `json:"src"`
	}
	if raw, ok := top["grants"]; ok && json.Unmarshal(raw, &grants) != nil {
		return
	}
	var references, added, removed int
	for _, grant := range grants {
		for _, src := range grant.Src {
			if referencesPeer(src, definitions) {
				references++
				break
			}
		}
	}
	if c.previousPeers != nil {
		for id := range current {
			if !c.previousPeers[id] {
				added++
			}
		}
		for id := range c.previousPeers {
			if !current[id] {
				removed++
			}
		}
	}
	c.previousPeers = current
	emit := func(kind string, count int) {
		c.gauges.Add(docACLSharing.Name, docACLSharing.Unit, docACLSharing.Description,
			float64(count), telemetry.Attrs{attrSharingKind: kind})
	}
	emit("external_grants", references)
	emit("peers_added", added)
	emit("peers_removed", removed)
}

func referencesPeer(src string, definitions map[string]externalTailnet) bool {
	kind, ref, ok := strings.Cut(src, "://")
	if !ok || (kind != "group" && kind != "tag") {
		return false
	}
	alias, selector, ok := strings.Cut(ref, "/")
	return ok && alias != "" && selector != "" && !strings.Contains(selector, "/") && definitions[alias].ID != ""
}
