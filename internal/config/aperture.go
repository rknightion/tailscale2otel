package config

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

const maxApertureAllowlistEntries = 32

var apertureIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

func validateApertureAllowlist(key string, ids []string) error {
	if len(ids) > maxApertureAllowlistEntries {
		return fmt.Errorf("%s: allow at most %d entries", key, maxApertureAllowlistEntries)
	}
	seen := make(map[string]struct{}, len(ids))
	for i, id := range ids {
		if !apertureIdentifier.MatchString(id) || strings.EqualFold(id, "other") {
			return fmt.Errorf("%s: entry %d must contain 1 to 128 ASCII identifier characters, begin with a letter or number, and differ from the reserved value other", key, i+1)
		}
		if _, found := seen[id]; found {
			return fmt.Errorf("%s: entry %d duplicates an earlier identifier", key, i+1)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func validApertureGatewayURL(raw, requiredPath string) bool {
	if strings.ContainsAny(raw, "%?#\\") || strings.ContainsFunc(raw, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && validURLPort(u.Host) &&
		u.User == nil && u.Path == requiredPath
}
