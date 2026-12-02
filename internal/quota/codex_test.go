package quota

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Fetch 仍執行正常 codex app-server；測試把自己的 protocol peer 放在隔離 PATH，無 production 注入工廠。
func init() {
	if os.Getenv("QUOTA_TEST_CODEX_PROCESS") != "" && len(os.Args) > 1 && os.Args[1] == "app-server" {
		os.Args = []string{os.Args[0], "-test.run=^TestCodexQuotaProcess$"}
	}
}

func fakeCodexOnPath(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "codex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	resolved, err := exec.LookPath("codex")
	if err != nil {
		t.Fatal(err)
	}
	resolvedBytes, err := os.ReadFile(resolved)
	if err != nil || filepath.Clean(resolved) != filepath.Join(dir, name) || !bytes.Equal(resolvedBytes, data) {
		t.Fatal("fake Codex CLI path or byte identity mismatch")
	}
}

func TestCodexQuotaRPC(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"success", "rpc-error", "eof", "missing-result", "server-request", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			timeout := 5 * time.Second
			if mode == "timeout" {
				timeout = 200 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestCodexQuotaProcess$")
			cmd.Env = append(os.Environ(), "QUOTA_TEST_CODEX_PROCESS="+mode)
			info, err := readCodexQuota(cmd)
			if mode == "success" {
				if err != nil {
					t.Fatal(err)
				}
				if got := FormatDisplay("codex", info); got != "5h 2% · Week 13%" {
					t.Fatalf("got %q", got)
				}
			} else if err == nil {
				t.Fatal("expected error")
			}
			if mode == "rpc-error" && !strings.Contains(err.Error(), "sign in required") {
				t.Fatalf("lost RPC error: %v", err)
			}
			if cmd.ProcessState == nil {
				t.Fatal("process not reaped")
			}
		})
	}
}

// Re-exec this test binary as a protocol peer, without an installed CLI or login.
func TestCodexQuotaProcess(t *testing.T) {
	mode := os.Getenv("QUOTA_TEST_CODEX_PROCESS")
	if mode == "" {
		return
	}
	dec, enc := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	read := func(want string) int {
		var request struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		if err := dec.Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Method != want {
			t.Fatalf("got %s; want %s", request.Method, want)
		}
		return request.ID
	}
	id := read("initialize")
	if mode == "auth-initialize" {
		_ = enc.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "chatgpt authentication required"}})
		var extra any
		_ = dec.Decode(&extra)
		os.Exit(0)
	}
	if mode == "auth-initialize-long" {
		_ = enc.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32600, "message": "chatgpt authentication required to read rate limits"}})
		var extra any
		_ = dec.Decode(&extra)
		os.Exit(0)
	}
	if mode == "timeout" {
		time.Sleep(time.Minute)
		os.Exit(1)
	}
	// Notifications must not be mistaken for responses.
	_ = enc.Encode(map[string]any{"method": "account/updated", "params": map[string]any{}})
	_ = enc.Encode(map[string]any{"id": id, "result": map[string]any{}})
	read("initialized")
	id = read("account/rateLimits/read")
	switch mode {
	case "eof":
		os.Exit(0)
	case "rpc-error":
		_ = enc.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "sign in required"}})
	case "auth-error":
		_ = enc.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "chatgpt authentication required"}})
	case "auth-error-long":
		_ = enc.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32600, "message": "chatgpt authentication required to read rate limits"}})
	case "auth-unrelated":
		_ = enc.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "network failed, not chatgpt authentication required"}})
	case "auth-unrelated-long":
		_ = enc.Encode(map[string]any{"id": id, "error": map[string]any{"code": -32600, "message": "network failed, not chatgpt authentication required to read rate limits"}})
	case "missing-result":
		_ = enc.Encode(map[string]any{"id": id, "result": nil})
	case "server-request":
		_ = enc.Encode(map[string]any{"id": 17, "method": "account/chatgptAuthTokens/refresh"})
	default:
		_ = enc.Encode(map[string]any{"id": id, "result": json.RawMessage(sampleCodexRateLimitsJSON)})
	}
	// Keep the peer alive: the caller must close stdin and terminate/reap it.
	var extra any
	_ = dec.Decode(&extra)
	os.Exit(0)
}

func TestQuotaFetchFailurePreservesCache(t *testing.T) {
	for _, provider := range []string{"codex", "antigravity", "kiro", "kiroacp"} {
		s := NewService()
		s.UseFetch(func(context.Context, string) (Snapshot, error) {
			return Snapshot{DisplayText: "—"}, errors.New("synthetic quota error")
		})
		previous := Snapshot{Provider: provider, DisplayText: "cached quota"}
		s.Store(provider, previous)
		got, err := s.RefreshManual(context.Background(), provider)
		if err == nil || got.DisplayText != previous.DisplayText || got.Error == "" {
			t.Fatalf("%s: snapshot=%+v err=%v", provider, got, err)
		}
	}
}

func TestSharedKiroQuotaRefresh(t *testing.T) {
	s := NewService()
	started := make(chan string, 1)
	release := make(chan struct{})
	fetchDone := make(chan error, 1)
	s.UseFetch(func(_ context.Context, provider string) (Snapshot, error) {
		started <- provider
		<-release
		return Snapshot{Provider: provider, DisplayText: "Credits 40%", UpdatedAt: time.Now()}, nil
	})
	go func() {
		_, err := s.RefreshManual(context.Background(), "kiroacp")
		fetchDone <- err
	}()
	provider := <-started
	during := s.Get("kiro")
	aliasDuring := s.Get("kiroacp")
	close(release)
	if err := <-fetchDone; err != nil {
		t.Fatal(err)
	}
	cooling, coolingErr := s.RefreshManual(context.Background(), "kiro")
	if provider != "kiro" || !during.Fetching || !aliasDuring.Fetching ||
		coolingErr != nil || cooling.Error == "" || cooling.Fetching {
		t.Fatalf("provider=%q during=%+v alias=%+v cooldown=%+v err=%v", provider, during, aliasDuring, cooling, coolingErr)
	}
	all := s.GetAll()
	if all["kiroacp"].DisplayText != "Credits 40%" || all["kiro"].DisplayText != all["kiroacp"].DisplayText {
		t.Fatalf("alias=%+v kiro=%+v", all["kiroacp"], all["kiro"])
	}
}
