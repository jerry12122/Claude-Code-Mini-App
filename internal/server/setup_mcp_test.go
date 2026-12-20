package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/mcpinstall"
)

func setupMCPTestEnv(t *testing.T) mcpinstall.Env {
	t.Helper()
	return mcpinstall.Env{Home: t.TempDir(), Getenv: func(string) string { return "" }}
}

func TestSetupMCPTargets(t *testing.T) {
	env := setupMCPTestEnv(t)
	cursor, _ := mcpinstall.TargetFor(agent.TypeCursor, env)
	os.MkdirAll(filepath.Dir(cursor.Path), 0o700)
	os.WriteFile(cursor.Path, []byte(`{"mcpServers":{"miniapp":{"url":"x"}}}`), 0o600)
	kiro, _ := mcpinstall.TargetFor(agent.TypeKiroACP, env)
	os.MkdirAll(filepath.Dir(kiro.Path), 0o700)
	os.WriteFile(kiro.Path, []byte(`{broken`), 0o600)

	srv, port, _ := newSetupForSave(t, setupOptions{mcpEnv: env})
	host, token := hostFor(port), setupTokenFromURL(t, srv.EntryURL())
	if status, _ := setupDo(t, http.MethodGet, srv.URL()+"/setup/mcp-targets", host, ""); status != 403 {
		t.Fatalf("沒有憑證應該 403，得到 %d", status)
	}
	status, raw := setupDo(t, http.MethodGet, srv.URL()+"/setup/mcp-targets", host, token)
	var got struct {
		Targets []setupMCPTarget `json:"targets"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || status != 200 {
		t.Fatalf("status=%d body=%s", status, raw)
	}
	if len(got.Targets) != len(mcpinstall.Agents) {
		t.Fatalf("targets = %+v", got.Targets)
	}
	for _, row := range got.Targets {
		switch row.Agent {
		case agent.TypeCursor:
			if !row.Installed || row.Error != "" || row.Path != cursor.Path {
				t.Errorf("cursor row = %+v", row)
			}
		case agent.TypeKiroACP:
			if row.Installed || row.Error == "" {
				t.Errorf("kiro row = %+v", row)
			}
		default:
			if row.Installed || row.Error != "" || row.Path == "" {
				t.Errorf("%s row = %+v", row.Agent, row)
			}
		}
	}
}

func TestSetupSaveMCPInvalid(t *testing.T) {
	srv, port, dir := newSetupForSave(t, setupOptions{
		mcpEnv:      setupMCPTestEnv(t),
		startNormal: func(context.Context) (*Server, error) { return nil, errors.New("不該啟動") },
	})
	base := config.SetupInput{Password: "longpassword", Port: port, DBPath: filepath.Join(dir, "app.db")}
	for name, mcp := range map[string]config.SetupMCP{
		"沒選 agent": {Install: true},
		"不認得":      {Install: true, Agents: []string{"telegram"}},
		"重複":       {Install: true, Agents: []string{agent.TypeCodex, agent.TypeCodex}},
	} {
		in := base
		in.MCP = mcp
		status, raw := setupPost(t, srv.URL()+"/setup/save", hostFor(port), setupTokenFromURL(t, srv.EntryURL()), mustSetupJSON(t, in))
		var got saveErrorBody
		if err := json.Unmarshal(raw, &got); err != nil || status != 400 || got.Field != "mcp.agents" {
			t.Fatalf("%s: status=%d body=%s", name, status, raw)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "config.yaml")); !os.IsNotExist(err) {
		t.Fatalf("不該寫出 config.yaml: %v", err)
	}
}

func TestSetupSaveInstallsMCP(t *testing.T) {
	env := setupMCPTestEnv(t)
	// Cursor 的設定檔壞掉：這一個要失敗、不動原檔、token 也不留。
	cursor, _ := mcpinstall.TargetFor(agent.TypeCursor, env)
	os.MkdirAll(filepath.Dir(cursor.Path), 0o700)
	os.WriteFile(cursor.Path, []byte(`{broken`), 0o600)

	srv, _, dir := newSetupForSave(t, setupOptions{
		mcpEnv: env,
		startNormal: func(context.Context) (*Server, error) {
			t.Error("不同埠不該切換")
			return nil, errors.New("不該切換")
		},
	})
	other := freePort(t)
	dbPath := filepath.Join(dir, "app.db")
	in := config.SetupInput{Password: "longpassword", Port: other, DBPath: dbPath,
		MCP: config.SetupMCP{Install: true, Agents: []string{agent.TypeCodex, agent.TypeCursor, agent.TypeClaude}}}
	status, raw := setupPost(t, srv.URL()+"/setup/save", hostFor(srvPort(t, srv)), setupTokenFromURL(t, srv.EntryURL()), mustSetupJSON(t, in))
	var got struct {
		Applied string           `json:"applied"`
		MCP     []setupMCPResult `json:"mcp"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || status != 200 || got.Applied != "restart_required" {
		t.Fatalf("status=%d body=%s", status, raw)
	}
	if strings.Contains(string(raw), "mcp_") && regexp.MustCompile(`mcp_[A-Z2-7]{20,}`).Match(raw) {
		t.Fatalf("回應不該帶 token：%s", raw)
	}
	if len(got.MCP) != 3 || !got.MCP[0].OK || got.MCP[1].OK || got.MCP[1].Error == "" || !got.MCP[2].OK {
		t.Fatalf("mcp results = %+v", got.MCP)
	}
	if data, _ := os.ReadFile(cursor.Path); string(data) != `{broken` {
		t.Fatalf("壞掉的設定檔被改成 %q", data)
	}

	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, stored, err := database.GetMCPSettings()
	if err != nil || !stored || !s.Enabled || s.MaxHops < db.MCPMaxHopsMin {
		t.Fatalf("MCP 設定 = %+v stored=%v err=%v", s, stored, err)
	}
	tokens, err := database.ListMCPTokens()
	if err != nil || len(tokens) != 2 {
		t.Fatalf("tokens = %+v err=%v", tokens, err)
	}
	hashes := map[string]string{}
	for _, tk := range tokens {
		hashes[tk.Hash] = tk.Name
	}
	wantURL := "http://127.0.0.1:" + itoa(other) + "/mcp"
	tokenRe := regexp.MustCompile(`Bearer (mcp_[A-Za-z0-9]+)`)
	for _, a := range []string{agent.TypeCodex, agent.TypeClaude} {
		tg, _ := mcpinstall.TargetFor(a, env)
		data, err := os.ReadFile(tg.Path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), wantURL) {
			t.Errorf("%s 沒寫入網址：\n%s", a, data)
		}
		m := tokenRe.FindSubmatch(data)
		if m == nil {
			t.Fatalf("%s 沒寫入 token：\n%s", a, data)
		}
		sum := sha256.Sum256(m[1])
		if name := hashes[hex.EncodeToString(sum[:])]; name != "安裝精靈："+tg.Label {
			t.Errorf("%s 的 token 對不到資料庫（name=%q）", a, name)
		}
	}
}

func TestSetupSaveMCPAllFailedKeepsServiceOff(t *testing.T) {
	env := setupMCPTestEnv(t)
	cursor, _ := mcpinstall.TargetFor(agent.TypeCursor, env)
	os.MkdirAll(filepath.Dir(cursor.Path), 0o700)
	os.WriteFile(cursor.Path, []byte(`[]`), 0o600)
	srv, _, dir := newSetupForSave(t, setupOptions{mcpEnv: env})
	dbPath := filepath.Join(dir, "app.db")
	in := config.SetupInput{Password: "longpassword", Port: freePort(t), DBPath: dbPath,
		MCP: config.SetupMCP{Install: true, Agents: []string{agent.TypeCursor}}}
	status, raw := setupPost(t, srv.URL()+"/setup/save", hostFor(srvPort(t, srv)), setupTokenFromURL(t, srv.EntryURL()), mustSetupJSON(t, in))
	if status != 200 || !strings.Contains(string(raw), `"ok":false`) {
		t.Fatalf("status=%d body=%s", status, raw)
	}
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if s, _, _ := database.GetMCPSettings(); s.Enabled {
		t.Fatal("全部失敗時不該打開 MCP")
	}
	if tokens, _ := database.ListMCPTokens(); len(tokens) != 0 {
		t.Fatalf("失敗的 token 沒刪：%+v", tokens)
	}
}

func TestSetupSaveMCPUsesWizardConfigDir(t *testing.T) {
	env := setupMCPTestEnv(t)
	picked := t.TempDir()
	srv, _, dir := newSetupForSave(t, setupOptions{mcpEnv: env})
	in := config.SetupInput{Password: "longpassword", Port: freePort(t), DBPath: filepath.Join(dir, "app.db"),
		AgentConfigDirs: map[string]string{agent.TypeClaude: picked},
		MCP:             config.SetupMCP{Install: true, Agents: []string{agent.TypeClaude, agent.TypeCodex}}}
	status, raw := setupPost(t, srv.URL()+"/setup/save", hostFor(srvPort(t, srv)), setupTokenFromURL(t, srv.EntryURL()), mustSetupJSON(t, in))
	if status != 200 {
		t.Fatalf("status=%d body=%s", status, raw)
	}
	// Claude 裝到第一頁指定的資料夾；Codex 沒指定，照舊用預設位置。
	if _, err := os.Stat(filepath.Join(picked, ".claude.json")); err != nil {
		t.Fatalf("沒裝到指定的資料夾：%v body=%s", err, raw)
	}
	if _, err := os.Stat(filepath.Join(env.Home, ".claude.json")); err == nil {
		t.Fatal("不該裝到家目錄")
	}
	if _, err := os.Stat(filepath.Join(env.Home, ".codex", "config.toml")); err != nil {
		t.Fatalf("Codex 沒裝到預設位置：%v", err)
	}
}
