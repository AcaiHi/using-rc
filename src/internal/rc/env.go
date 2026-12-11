package rc

import (
	"regexp"
	"strings"
)

var dropEnvPattern = regexp.MustCompile(`(?i)^(CLAUDE.*|NO_COLOR|FORCE_COLOR|TERM|COLORTERM|WT_SESSION|WT_PROFILE_ID)$`)

// ShouldDropEnvKey returns true if key belongs to the transient session/terminal variables
// that corrupt newly spawned Windows Terminal tabs when inherited.
func ShouldDropEnvKey(key string) bool {
	return dropEnvPattern.MatchString(key)
}

// FilterInheritedEnv removes transient CLAUDE*/color/WT_* environment variables from baseEnv
// unless isPersistent(key) reports that the variable is configured persistently in User/Machine scope.
func FilterInheritedEnv(baseEnv []string, isPersistent func(key string) bool) []string {
	out := make([]string, 0, len(baseEnv))
	for _, entry := range baseEnv {
		eq := strings.IndexByte(entry, '=')
		if eq <= 0 {
			out = append(out, entry)
			continue
		}
		key := entry[:eq]
		if ShouldDropEnvKey(key) {
			if isPersistent != nil && isPersistent(key) {
				out = append(out, entry)
			}
			continue
		}
		out = append(out, entry)
	}
	return out
}
