// Package endpoint interprets the endpoint fields shared by the flow stores.
package endpoint

import (
	"net"
	"strings"
)

// Unidentified labels an endpoint that carries no usable identity.
const Unidentified = "unidentified"

// The flow processor emits these collapse sentinels instead of a device name.
const (
	external = "external"
	unknown  = "unknown"
)

// PolicyIdentity names an endpoint of an unexplained relationship in the order
// an operator writes a rule: tags, owner, then device name or address.
func PolicyIdentity(tags, user, node, addrPort string) string {
	switch {
	case tags != "":
		return tags
	case user != "":
		return user
	default:
		return PeerIdentity(node, addrPort)
	}
}

// PeerIdentity names a single device rather than grouping peers by tag or
// owner. It prefers a resolved name, then a bare address, then a collapse
// sentinel. An entirely absent identity still gets a label so it counts.
func PeerIdentity(node, addrPort string) string {
	if node != "" && node != external && node != unknown {
		return node
	}
	if addrPort != "" {
		host, _, err := net.SplitHostPort(addrPort)
		if err != nil {
			return addrPort
		}
		if host != "" {
			return host
		}
	}
	if node != "" {
		return node
	}
	return Unidentified
}

// SplitTags yields the individual tags from a comma-joined endpoint field,
// ignoring whitespace and empty entries. An absent set yields nil.
func SplitTags(joined string) []string {
	if joined == "" {
		return nil
	}
	parts := strings.Split(joined, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
