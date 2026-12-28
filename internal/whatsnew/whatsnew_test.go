package whatsnew

import (
	"strings"
	"testing"
)

func TestCollect(t *testing.T) {
	notes := []Note{
		{Version: "0.36.0", Features: []string{"c"}},
		{Version: "0.35.0", Features: []string{"b"}},
		{Version: "0.10.0", Features: []string{"ten"}},
	}
	for _, c := range []struct{ seen, running, want string }{
		{"0.34.0", "0.36.0", "c,b"},
		{"0.35.0", "0.36.0", "c"},
		{"0.36.0", "0.36.0", ""},
		{"0.9.0", "0.10.0", "ten"},
		{"", "0.35.0", "b,ten"}, // 有紀錄功能之前升級上來
	} {
		if got := strings.Join(collect(notes, c.seen, c.running).Features, ","); got != c.want {
			t.Errorf("seen=%q running=%q got %q want %q", c.seen, c.running, got, c.want)
		}
	}
}

func TestEmbeddedNotesParse(t *testing.T) {
	got := Since("", "0.35.0")
	if len(got.Action) == 0 || len(got.Features) == 0 || len(got.Security) == 0 {
		t.Fatalf("0.35.0 的重點不完整: %+v", got)
	}
}
