package ws

import "testing"

func TestCapPermissionAuto(t *testing.T) {
	for _, c := range []struct{ manager, requested, want string }{
		{"default", "auto", "default"},
		{"acceptEdits", "auto", "acceptEdits"},
		{"auto", "acceptEdits", "acceptEdits"},
		{"auto", "bypassPermissions", "auto"},
		{"bypassPermissions", "auto", "auto"},
	} {
		if got := capPermissionToManager("claude", c.requested, "claude", c.manager); got != c.want {
			t.Errorf("manager %s requested %s = %q, want %q", c.manager, c.requested, got, c.want)
		}
	}
}
