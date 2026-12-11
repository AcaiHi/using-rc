package rc

import "testing"

func TestFilterInheritedEnv(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"CLAUDE_CODE_BRIDGE_SESSION_ID=abc",
		"CLAUDE_CODE_CHILD_SESSION=1",
		"CLAUDE_CUSTOM_PERSIST=keepme",
		"NO_COLOR=1",
		"FORCE_COLOR=0",
		"TERM=dumb",
		"COLORTERM=truecolor",
		"WT_SESSION=1111",
		"WT_PROFILE_ID=2222",
		"USERPROFILE=/home/dev",
		"MALFORMED_ENTRY",
	}

	persistent := map[string]bool{
		"CLAUDE_CUSTOM_PERSIST": true,
	}

	got := FilterInheritedEnv(base, func(k string) bool { return persistent[k] })
	seen := map[string]bool{}
	for _, kv := range got {
		seen[kv] = true
	}

	mustKeep := []string{
		"PATH=/usr/bin",
		"CLAUDE_CUSTOM_PERSIST=keepme",
		"USERPROFILE=/home/dev",
		"MALFORMED_ENTRY",
	}
	for _, k := range mustKeep {
		if !seen[k] {
			t.Errorf("expected %q to be preserved", k)
		}
	}

	mustDrop := []string{
		"CLAUDE_CODE_BRIDGE_SESSION_ID=abc",
		"CLAUDE_CODE_CHILD_SESSION=1",
		"NO_COLOR=1",
		"FORCE_COLOR=0",
		"TERM=dumb",
		"COLORTERM=truecolor",
		"WT_SESSION=1111",
		"WT_PROFILE_ID=2222",
	}
	for _, k := range mustDrop {
		if seen[k] {
			t.Errorf("expected transient variable %q to be dropped", k)
		}
	}
}
