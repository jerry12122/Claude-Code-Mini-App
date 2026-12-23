//go:build windows

package autostart

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestStoreRoundTrip(t *testing.T) {
	store := testStore(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// 測試行程本身在 go-build 底下，Set(true) 會被拒絕；這裡直接寫測試子機碼驗證讀寫。
	cmd, err := BuildCommand(mustAbs(t, exe), "")
	if err != nil {
		t.Fatal(err)
	}

	if snap, err := store.Status(); err != nil || snap.State != StateOff {
		t.Fatalf("初始應為關: %+v %v", snap, err)
	}

	if err := store.writeRun(cmd); err != nil {
		t.Fatal(err)
	}
	if err := store.writeRun(cmd); err != nil {
		t.Fatal(err)
	}
	raw, err := store.readRun()
	if err != nil || raw != cmd {
		t.Fatalf("重複寫入應冪等: %q %v", raw, err)
	}

	stale, err := BuildCommand(filepath.Join(t.TempDir(), "moved.exe"), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.writeRun(stale); err != nil {
		t.Fatal(err)
	}
	raw, err = store.readRun()
	if err != nil || raw != stale {
		t.Fatalf("改寫失效路徑: %q %v", raw, err)
	}

	if err := store.deleteRun(); err != nil {
		t.Fatal(err)
	}
	if raw, err := store.readRun(); err != nil || raw != "" {
		t.Fatalf("關閉後應沒有值: %q %v", raw, err)
	}

	if _, err := store.Set(true); err != ErrEphemeralExe {
		t.Fatalf("go test 暫存檔應拒絕打開，得到 %v", err)
	}
}

func testStore(t *testing.T) Store {
	t.Helper()
	root := `Software\ClaudeMiniAppAutostartTest\` + filepath.Base(t.TempDir())
	store := Store{
		RunKey:      root + `\Run`,
		ApprovedKey: root + `\StartupApproved`,
		ValueName:   "ClaudeMiniAppTest",
	}
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, store.RunKey)
		_ = registry.DeleteKey(registry.CURRENT_USER, store.ApprovedKey)
		_ = registry.DeleteKey(registry.CURRENT_USER, root)
		_ = registry.DeleteKey(registry.CURRENT_USER, `Software\ClaudeMiniAppAutostartTest`)
	})
	return store
}

func mustAbs(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}
