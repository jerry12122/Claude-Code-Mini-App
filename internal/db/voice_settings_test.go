package db

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestVoiceSettingsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := d.VoiceSettings(); err != nil || s.Enabled || s.Provider != VoiceAntigravity || !s.Taiwan {
		t.Fatalf("預設值=%+v err=%v，應為關閉", s, err)
	}
	if _, err := d.UpdateVoiceSettings(func(s *VoiceSettings) error {
		s.Enabled, s.Gemini.Key, s.OpenRouter.Language, s.Vocabulary = true, "key", "", []string{}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if _, err := d.UpdateVoiceSettings(func(s *VoiceSettings) error { s.Enabled = false; return refused }); !errors.Is(err, refused) {
		t.Fatalf("err=%v", err)
	}
	d.Close()

	if d, err = Open(path); err != nil { // 重開後仍在，清空的欄位不會變回預設
		t.Fatal(err)
	}
	defer d.Close()
	s, err := d.VoiceSettings()
	if err != nil || !s.Enabled || s.Gemini.Key != "key" || s.OpenRouter.Language != "" || len(s.Vocabulary) != 0 || s.Antigravity.Model != "gemini-helium-low" {
		t.Fatalf("重開後=%+v err=%v", s, err)
	}

	if _, err := d.Exec(`UPDATE settings SET value = '{broken' WHERE key = 'voice'`); err != nil {
		t.Fatal(err)
	}
	if s, err := d.VoiceSettings(); err != nil || s.Enabled {
		t.Fatalf("內容損壞時應關閉: %+v %v", s, err)
	}
}
