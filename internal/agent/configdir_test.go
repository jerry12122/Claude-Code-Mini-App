package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// resetDefaultDirs 清掉之前測試留下的指定位置。
func resetDefaultDirs(t *testing.T) {
	t.Helper()
	defaultDirs.mu.Lock()
	defaultDirs.orig = nil
	defaultDirs.override = nil
	defaultDirs.mu.Unlock()
	t.Cleanup(func() {
		defaultDirs.mu.Lock()
		defaultDirs.orig = nil
		defaultDirs.override = nil
		defaultDirs.mu.Unlock()
	})
}

func TestDefaultConfigDirDetection(t *testing.T) {
	resetDefaultDirs(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	os.Unsetenv("CODEX_HOME")

	if got, src := AutoConfigDir(TypeCodex); got != filepath.Join(home, ".codex") || src != ConfigDirSourceHome {
		t.Fatalf("沒設環境變數時應找家目錄：%q %q", got, src)
	}
	envDir := filepath.Join(home, "codex-env")
	t.Setenv("CODEX_HOME", envDir)
	if got, src := AutoConfigDir(TypeCodex); got != envDir || src != ConfigDirSourceEnv {
		t.Fatalf("伺服器環境有 CODEX_HOME 時應用它：%q %q", got, src)
	}

	picked := filepath.Join(home, "picked")
	if err := ApplyDefaultConfigDir(TypeCodex, picked, ConfigDirSourceSettings); err != nil {
		t.Fatal(err)
	}
	if DefaultConfigDir(TypeCodex) != picked || DefaultConfigDirSource(TypeCodex) != ConfigDirSourceSettings {
		t.Fatalf("指定後應改用指定位置：%q", DefaultConfigDir(TypeCodex))
	}
	if got, _ := AutoConfigDir(TypeCodex); got != envDir {
		t.Fatalf("自動偵測的結果應保留原本的環境值：%q", got)
	}
	// 帳號自己設了 CODEX_HOME 就不受預設位置影響。
	acc := &Account{Name: "work", Set: []EnvVar{{Key: "CODEX_HOME", Value: "/x/work"}}}
	if AccountConfigDir(TypeCodex, acc) != "/x/work" {
		t.Fatal("帳號自己的設定目錄優先")
	}

	// 重新載入系統環境變數把 CODEX_HOME 改掉時，指定位置要套回去。
	os.Setenv("CODEX_HOME", "/from/system")
	if err := ReapplyDefaultConfigDirs([]string{"PATH", "CODEX_HOME"}); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("CODEX_HOME") != picked {
		t.Fatalf("指定位置應套回去：%q", os.Getenv("CODEX_HOME"))
	}

	if err := ApplyDefaultConfigDir(TypeCodex, "", ""); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("CODEX_HOME") != "/from/system" || DefaultConfigDirSource(TypeCodex) != ConfigDirSourceEnv {
		t.Fatalf("取消指定後應回到系統的值：%q", os.Getenv("CODEX_HOME"))
	}
}

func TestNormalizeConfigDir(t *testing.T) {
	home, _ := os.UserHomeDir()
	if home == "" {
		t.Skip("沒有家目錄")
	}
	if got, err := NormalizeConfigDir(" ~/.claude "); err != nil || got != filepath.Join(home, ".claude") {
		t.Fatalf("~ 要展開：%q %v", got, err)
	}
	if got, err := NormalizeConfigDir(""); err != nil || got != "" {
		t.Fatalf("空字串原樣回傳：%q %v", got, err)
	}
	if _, err := NormalizeConfigDir("relative"); err == nil {
		t.Fatal("相對路徑要拒絕")
	}
}
