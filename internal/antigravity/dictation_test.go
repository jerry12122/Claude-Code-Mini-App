package antigravity

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/stt"
)

// dictationEvent 是假 agy 寫下的一筆紀錄。
type dictationEvent struct {
	Event  string         // start、rpc、clean
	Args   []string       `json:",omitempty"`
	Dir    string         `json:",omitempty"`
	Files  int            `json:",omitempty"`
	ID     string         `json:",omitempty"` // 這個程序開的對話
	Addr   string         `json:",omitempty"` // 程序還活著時連得上
	Alive  bool           `json:",omitempty"`
	Method string         `json:",omitempty"`
	Params map[string]any `json:",omitempty"`
	Result map[string]any `json:",omitempty"`
}

func dictationLog(e dictationEvent) {
	f, err := os.OpenFile(os.Getenv("FAKE_AGY_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(4)
	}
	defer f.Close()
	raw, _ := json.Marshal(e)
	_, _ = f.Write(append(raw, '\n'))
}

func readDictationLog(path string) []dictationEvent {
	raw, _ := os.ReadFile(path)
	var out []dictationEvent
	for line := range strings.Lines(string(raw)) {
		var e dictationEvent
		if json.Unmarshal([]byte(line), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

func eventsOf(path, kind string) (out []dictationEvent) {
	for _, e := range readDictationLog(path) {
		if e.Event == kind || e.Method == kind {
			out = append(out, e)
		}
	}
	return out
}

// fakeDictation 扮演 agy。mode 以逗號分隔，可同時指定 ACP 與清理的行為。
func fakeDictation(mode string) {
	has := func(name string) bool { return slices.Contains(strings.Split(mode, ","), name) }
	log := os.Getenv("FAKE_AGY_LOG")
	if os.Args[1] == "conversations" {
		alive := false
		for _, e := range eventsOf(log, "start") {
			if e.ID != os.Args[len(os.Args)-1] {
				continue
			}
			if c, err := net.Dial("tcp", e.Addr); err == nil {
				alive = true
				c.Close()
			}
		}
		dictationLog(dictationEvent{Event: "clean", Args: os.Args[1:], Alive: alive})
		if alive || has("clean-fails") || has("clean-fails-once") && len(eventsOf(log, "clean")) == 1 {
			os.Exit(1)
		}
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(5)
	}
	dir, _ := os.Getwd()
	if os.Args[1] == "tool" { // 扮演 agy 自己啟動的 MCP 工具：主程序結束後還會活著
		dictationLog(dictationEvent{Event: "start", Dir: dir, Addr: ln.Addr().String()})
		time.Sleep(20 * time.Second)
		return
	}
	files, _ := os.ReadDir(dir)
	starts := len(eventsOf(log, "start"))
	session := fmt.Sprintf("voice-%d", starts+1)
	dictationLog(dictationEvent{Event: "start", Args: os.Args[1:], Dir: dir, Files: len(files), ID: session, Addr: ln.Addr().String()})
	if has("starts-tool") {
		_ = exec.Command(os.Args[0], "tool").Start()
	}
	if has("dies-first") && starts == 0 {
		os.Exit(1)
	}
	send := func(v map[string]any) {
		v["jsonrpc"] = "2.0"
		_ = json.NewEncoder(os.Stdout).Encode(v)
	}
	update := func(kind string, fields map[string]any) {
		fields["sessionUpdate"] = kind
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": session, "update": fields}})
	}
	say := func(text string) {
		update("agent_message_chunk", map[string]any{"content": map[string]any{"type": "text", "text": text}})
	}
	var prompt any
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(nil, 32<<20)
	for sc.Scan() {
		var req struct {
			ID     any
			Method string
			Params map[string]any
			Result map[string]any
		}
		_ = json.Unmarshal(sc.Bytes(), &req)
		dictationLog(dictationEvent{Event: "rpc", Method: req.Method, Params: req.Params, Result: req.Result})
		var result any = map[string]any{}
		switch req.Method {
		case "": // 授權請求的回覆
			send(map[string]any{"id": prompt, "result": map[string]any{"stopReason": "end_turn"}})
			continue
		case "initialize":
			result = map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"promptCapabilities": map[string]any{"audio": !has("no-audio")}}}
		case "session/new":
			if has("login") {
				send(map[string]any{"id": req.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
				continue
			}
			result = map[string]any{"sessionId": session,
				"modes":  map[string]any{"currentModeId": "accept-edits", "availableModes": []any{map[string]any{"id": "default"}, map[string]any{"id": "accept-edits"}}},
				"models": map[string]any{"availableModels": []any{map[string]any{"modelId": "gemini-helium-low"}, map[string]any{"modelId": "gemini-neon-low"}}}}
		case "session/prompt":
			prompt = req.ID
			switch {
			case has("hang"):
				continue
			case has("error"):
				send(map[string]any{"id": req.ID, "error": map[string]any{"code": -32603, "message": "PRIVATE"}})
				continue
			case has("quota"):
				send(map[string]any{"id": req.ID, "error": map[string]any{"code": -32000, "message": "RESOURCE_EXHAUSTED: Quota reached"}})
				continue
			case has("tool"):
				say("已建立")
				update("tool_call", map[string]any{"toolCallId": "t1", "title": "Write", "status": "in_progress"})
				time.Sleep(time.Minute)
			case has("permission"):
				say("已建立")
				send(map[string]any{"id": "p1", "method": "session/request_permission", "params": map[string]any{"sessionId": session,
					"toolCall": map[string]any{"toolCallId": "t1", "title": "Write"},
					"options":  []any{map[string]any{"optionId": "yes", "kind": "allow_once"}, map[string]any{"optionId": "no", "kind": "reject_once"}}}})
				continue
			}
			update("agent_thought_chunk", map[string]any{"content": map[string]any{"type": "text", "text": "THOUGHT"}})
			say(" 先不要")
			say(" commit\n")
			result = map[string]any{"stopReason": "end_turn"}
			if has("refusal") {
				result = map[string]any{"stopReason": "refusal"}
			}
		}
		if req.Method == "session/new" && has("slow-start") {
			time.Sleep(300 * time.Millisecond)
		}
		if req.ID != nil {
			send(map[string]any{"id": req.ID, "result": result})
		}
	}
}

const testModel = "gemini-helium-low"

func newDictationTest(t *testing.T, mode string) (*Dictator, string) {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "agy.jsonl")
	t.Setenv("CC_AGY_BIN", bin)
	t.Setenv("FAKE_AGY_DICTATION", mode)
	t.Setenv("FAKE_AGY_LOG", log)
	d := NewDictator()
	t.Cleanup(d.Shutdown)
	return d, log
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("等不到：%s", what)
		}
	}
}

func code(err error) string {
	var e *stt.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return fmt.Sprint(err)
}

// checkNothingLeft 關閉後確認沒有殘留程序與暫存資料夾，並回傳清理紀錄。
func checkNothingLeft(t *testing.T, d *Dictator, log string) []dictationEvent {
	t.Helper()
	d.Shutdown()
	for _, e := range eventsOf(log, "start") {
		if c, err := net.Dial("tcp", e.Addr); err == nil {
			c.Close()
			t.Error("程序還活著")
		}
		if _, err := os.Stat(e.Dir); !os.IsNotExist(err) {
			t.Errorf("暫存資料夾還在: %v", err)
		}
	}
	return eventsOf(log, "clean")
}

func TestDictationTranscribes(t *testing.T) {
	d, log := newDictationTest(t, "ok")
	text, err := d.Transcribe(context.Background(), testModel, []string{"Codex", "README"}, []byte("sound"), "audio/mp4")
	if err != nil || text != "先不要 commit" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	starts := eventsOf(log, "start")
	if len(starts) != 1 || !slices.Equal(starts[0].Args, []string{"acp", "--disable-telemetry"}) || starts[0].Files != 0 {
		t.Fatalf("啟動=%+v，應在空資料夾、關閉遙測、不略過權限", starts)
	}
	here, _ := os.Getwd()
	if starts[0].Dir == here {
		t.Fatal("不該在伺服器的資料夾執行")
	}
	session := eventsOf(log, "session/new")[0].Params
	if servers, ok := session["mcpServers"].([]any); !ok || len(servers) != 0 {
		t.Fatalf("session/new=%v，不該帶 MCP server", session)
	}
	if mode := eventsOf(log, "session/set_mode"); len(mode) != 1 || mode[0].Params["modeId"] != "default" {
		t.Fatalf("應改回要授權的模式: %v", mode)
	}
	if model := eventsOf(log, "session/set_model"); len(model) != 1 || model[0].Params["modelId"] != testModel {
		t.Fatalf("模型=%v", model)
	}
	parts := eventsOf(log, "session/prompt")[0].Params["prompt"].([]any)
	ask, sound := parts[0].(map[string]any), parts[1].(map[string]any)
	if sound["type"] != "audio" || sound["mimeType"] != "audio/mp4" || sound["data"] != base64.StdEncoding.EncodeToString([]byte("sound")) {
		t.Fatalf("附件=%v", sound)
	}
	if s := ask["text"].(string); !strings.Contains(s, "Codex、README") || !strings.Contains(s, "不要硬套") || !strings.Contains(s, "不要用工具") {
		t.Fatalf("指示=%q", s)
	}
	clean := checkNothingLeft(t, d, log)
	if len(clean) != 1 || clean[0].Alive || !slices.Equal(clean[0].Args, []string{"conversations", "clean", "--yes", "voice-1"}) {
		t.Fatalf("清理=%+v，應在程序結束後只刪這一筆", clean)
	}
}

func TestDictationWithoutTerms(t *testing.T) {
	d, log := newDictationTest(t, "ok")
	if _, err := d.Transcribe(context.Background(), testModel, nil, []byte("sound"), "audio/mp4"); err != nil {
		t.Fatal(err)
	}
	ask := eventsOf(log, "session/prompt")[0].Params["prompt"].([]any)[0].(map[string]any)["text"].(string)
	if strings.Contains(ask, "常用的詞") {
		t.Fatalf("沒有詞彙時不該提到詞彙: %q", ask)
	}
}

func TestDictationFailures(t *testing.T) {
	for _, tc := range []struct {
		mode, code string
		cleans     int
	}{
		{"login", stt.CodeLoginRequired, 0},
		{"quota", stt.CodeQuota, 1},
		{"tool", stt.CodeFailed, 1},
		{"permission", stt.CodeFailed, 1},
		{"error", stt.CodeFailed, 1},
		{"refusal", stt.CodeFailed, 1},
		{"no-audio", stt.CodeFailed, 0},
		{"hang", stt.CodeTimeout, 1},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			d, log := newDictationTest(t, tc.mode)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if tc.mode == "hang" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 2*time.Second)
				defer stop()
			}
			text, err := d.Transcribe(ctx, testModel, nil, []byte("sound"), "audio/mp4")
			if text != "" || code(err) != tc.code {
				t.Fatalf("text=%q err=%v，應為 %s", text, err, tc.code)
			}
			if err != nil && strings.Contains(err.Error(), "PRIVATE") {
				t.Fatalf("錯誤洩漏內容: %v", err)
			}
			if n := len(eventsOf(log, "session/prompt")); n > 1 {
				t.Fatalf("不該自動重試，送了 %d 次", n)
			}
			if tc.mode == "permission" {
				reply := eventsOf(log, "rpc")
				if out, _ := reply[len(reply)-1].Result["outcome"].(map[string]any); out["optionId"] != "no" {
					t.Fatalf("授權請求應被拒絕: %+v", reply[len(reply)-1])
				}
			}
			clean := checkNothingLeft(t, d, log)
			if len(clean) != tc.cleans {
				t.Fatalf("清理=%+v，應為 %d 次", clean, tc.cleans)
			}
			for _, e := range clean {
				if e.Alive || !slices.Equal(e.Args, []string{"conversations", "clean", "--yes", "voice-1"}) {
					t.Fatalf("清理=%+v", e)
				}
			}
		})
	}
	t.Run("找不到 agy", func(t *testing.T) {
		t.Setenv("CC_AGY_BIN", filepath.Join(t.TempDir(), "none"))
		d := NewDictator()
		defer d.Shutdown()
		if _, err := d.Transcribe(context.Background(), testModel, nil, []byte("sound"), "audio/mp4"); code(err) != stt.CodeFailed {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestDictationCancelledRequestIsCleaned(t *testing.T) {
	d, log := newDictationTest(t, "hang")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := d.Transcribe(ctx, testModel, nil, []byte("sound"), "audio/mp4")
		done <- err
	}()
	waitFor(t, "開始辨識", func() bool { return len(eventsOf(log, "session/prompt")) == 1 })
	cancel()
	if err := <-done; err == nil {
		t.Fatal("取消後應回錯誤")
	}
	if clean := checkNothingLeft(t, d, log); len(clean) != 1 || clean[0].Alive {
		t.Fatalf("清理=%+v", clean)
	}
}

// 對話建立後、拿到編號前就取消，也不能留下空對話。
func TestDictationCancelledWhileOpeningIsCleaned(t *testing.T) {
	d, log := newDictationTest(t, "slow-start")
	d.Prepare(testModel)
	waitFor(t, "開始建立對話", func() bool { return len(eventsOf(log, "session/new")) == 1 })
	d.Discard()
	if clean := checkNothingLeft(t, d, log); len(clean) != 1 {
		t.Fatalf("清理=%+v", clean)
	}
}

func TestDictationUnavailableModelIsCleaned(t *testing.T) {
	d, log := newDictationTest(t, "ok")
	_, err := d.Transcribe(context.Background(), "gone", nil, []byte("sound"), "audio/mp4")
	var failed *stt.Error
	if !errors.As(err, &failed) || failed.Code != stt.CodeModel {
		t.Fatalf("模型不存在應提示換模型: %v", err)
	}
	if clean := checkNothingLeft(t, d, log); len(clean) != 1 {
		t.Fatalf("清理=%+v", clean)
	}
}

func TestDictationStopsToolsStartedByCLI(t *testing.T) {
	d, log := newDictationTest(t, "starts-tool")
	d.Prepare(testModel)
	waitFor(t, "工具啟動", func() bool { return len(eventsOf(log, "start")) == 2 })
	waitFor(t, "預備完成", func() bool { return len(eventsOf(log, "session/set_model")) == 1 })
	checkNothingLeft(t, d, log)
}

func TestDictationCleanupRetriesOnce(t *testing.T) {
	for _, mode := range []string{"clean-fails-once", "clean-fails"} {
		t.Run(mode, func(t *testing.T) {
			d, log := newDictationTest(t, mode)
			if text, err := d.Transcribe(context.Background(), testModel, nil, []byte("sound"), "audio/mp4"); err != nil || text == "" {
				t.Fatalf("清理失敗不該影響結果: %q %v", text, err)
			}
			if clean := checkNothingLeft(t, d, log); len(clean) != 2 {
				t.Fatalf("清理了 %d 次，應為 2", len(clean))
			}
		})
	}
}

func TestDictationUsesPreparedProcess(t *testing.T) {
	for _, mode := range []string{"ok", "slow-start"} { // 還沒預備好就講完時，要等同一個程序
		t.Run(mode, func(t *testing.T) {
			d, log := newDictationTest(t, mode)
			d.Prepare(testModel)
			if mode == "ok" {
				waitFor(t, "預備完成", func() bool { return len(eventsOf(log, "session/set_model")) == 1 })
			}
			if text, err := d.Transcribe(context.Background(), testModel, nil, []byte("sound"), "audio/mp4"); err != nil || text != "先不要 commit" {
				t.Fatalf("text=%q err=%v", text, err)
			}
			if clean := checkNothingLeft(t, d, log); len(eventsOf(log, "start")) != 1 || len(clean) != 1 {
				t.Fatalf("應只用預備好的那一個程序: %+v", eventsOf(log, "start"))
			}
		})
	}
}

func TestDictationKeepsOnePreparedProcess(t *testing.T) {
	d, log := newDictationTest(t, "ok")
	d.Prepare(testModel)
	waitFor(t, "第一個預備完成", func() bool { return len(eventsOf(log, "session/set_model")) == 1 })
	d.Prepare(testModel)
	waitFor(t, "舊的收拾掉", func() bool { return len(eventsOf(log, "clean")) == 1 })
	waitFor(t, "第二個預備完成", func() bool { return len(eventsOf(log, "session/set_model")) == 2 })
	if clean := checkNothingLeft(t, d, log); len(clean) != 2 {
		t.Fatalf("清理=%+v", clean)
	}
}

func TestDictationDropsUnusedProcess(t *testing.T) {
	for name, drop := range map[string]func(*Dictator){
		"取消":  (*Dictator).Discard,
		"過期":  func(*Dictator) {},
		"關閉中": func(d *Dictator) { go d.Shutdown() },
	} {
		t.Run(name, func(t *testing.T) {
			d, log := newDictationTest(t, "ok")
			if name == "過期" {
				d.idle = 2 * time.Second
			}
			d.Prepare(testModel)
			waitFor(t, "預備完成", func() bool { return len(eventsOf(log, "session/set_model")) == 1 })
			drop(d)
			waitFor(t, "收拾掉", func() bool { return len(eventsOf(log, "clean")) == 1 })
			if name != "關閉中" { // 之後仍可辨識，改用新的程序
				if text, err := d.Transcribe(context.Background(), testModel, nil, []byte("sound"), "audio/mp4"); err != nil || text == "" {
					t.Fatalf("text=%q err=%v", text, err)
				}
				if n := len(eventsOf(log, "start")); n != 2 {
					t.Fatalf("啟動 %d 次，應為 2", n)
				}
			}
			checkNothingLeft(t, d, log)
		})
	}
}

func TestDictationRecoversFromBadPreparation(t *testing.T) {
	d, log := newDictationTest(t, "dies-first")
	d.Prepare(testModel)
	waitFor(t, "預備失敗", func() bool { return len(eventsOf(log, "start")) == 1 })
	if text, err := d.Transcribe(context.Background(), testModel, nil, []byte("sound"), "audio/mp4"); err != nil || text == "" {
		t.Fatalf("預備失敗後應改用新的程序: %q %v", text, err)
	}
	checkNothingLeft(t, d, log)

	// 設定改了模型就不能用舊模型預備的程序。
	d, log = newDictationTest(t, "ok")
	d.Prepare(testModel)
	waitFor(t, "預備完成", func() bool { return len(eventsOf(log, "session/set_model")) == 1 })
	if _, err := d.Transcribe(context.Background(), "gemini-neon-low", nil, []byte("sound"), "audio/mp4"); err != nil {
		t.Fatal(err)
	}
	models := eventsOf(log, "session/set_model")
	if len(models) != 2 || models[1].Params["modelId"] != "gemini-neon-low" {
		t.Fatalf("模型=%+v", models)
	}
	if clean := checkNothingLeft(t, d, log); len(clean) != 2 {
		t.Fatalf("清理=%+v", clean)
	}
}

func TestDictationAfterShutdown(t *testing.T) {
	d, log := newDictationTest(t, "ok")
	d.Shutdown()
	d.Prepare(testModel)
	if _, err := d.Transcribe(context.Background(), testModel, nil, []byte("sound"), "audio/mp4"); err == nil {
		t.Fatal("關閉後不該再辨識")
	}
	if n := len(eventsOf(log, "start")); n != 0 {
		t.Fatalf("關閉後啟動了 %d 個程序", n)
	}
}
