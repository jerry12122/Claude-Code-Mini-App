package mcp

// 臨時密文傳輸的 MCP 工具：agent 只能要求密文、用密文跑本機指令、查看與撤銷；
// 任何工具的結果、錯誤都不含密文值，輸出一律先遮罩再回傳。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	gomcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/shell"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/vault"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

const (
	defaultSecretRunTimeout = 60 * time.Second
	maxSecretRunTimeout     = 600 * time.Second
	maxSecretRunOutput      = 64 * 1024 // 每條輸出串流
)

// interpreters 是能執行任意內容的直譯器與 shell（比對時忽略大小寫、副檔名與結尾的版本號）。
var interpreters = map[string]bool{
	"python": true, "py": true, "pypy": true, "node": true, "deno": true, "bun": true,
	"ruby": true, "perl": true, "php": true, "lua": true, "powershell": true, "pwsh": true,
	"cmd": true, "bash": true, "sh": true, "zsh": true, "fish": true, "dash": true, "ksh": true, "wsl": true,
	"cscript": true, "wscript": true, "rscript": true, "mshta": true, "osascript": true, "tclsh": true,
}

// launchers 會把後面的引數當成另一個指令執行；引數裡出現直譯器就等同直接執行它（env python、sudo bash）。
// 單純 sudo ls 這類不含直譯器的用法不受影響。
var launchers = map[string]bool{
	"env": true, "xargs": true, "nohup": true, "busybox": true, "sudo": true, "doas": true,
	"timeout": true, "nice": true, "setsid": true, "stdbuf": true, "command": true, "exec": true, "start": true,
}

var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// baseName 回傳可執行檔的小寫基本名稱，去掉常見副檔名與結尾的版本號（python3.12 → python）。
func baseName(executable string) string {
	b := strings.ToLower(path.Base(strings.ReplaceAll(strings.TrimSpace(executable), `\`, "/")))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".com"} {
		b = strings.TrimSuffix(b, ext)
	}
	return strings.TrimRight(b, "0123456789._-")
}

// isInterpreter 判斷這個指令能不能執行任意內容：可執行檔本身是直譯器，或是 launcher 且引數中有直譯器。
func isInterpreter(executable string, args []string) bool {
	if b := baseName(executable); interpreters[b] || strings.HasPrefix(b, "pwsh") || strings.HasPrefix(b, "powershell") {
		return true
	}
	if !launchers[baseName(executable)] {
		return false
	}
	for _, a := range args {
		if !strings.HasPrefix(a, "-") && interpreters[baseName(a)] {
			return true
		}
	}
	return false
}

// --- request_secret ---

type requestSecretIn struct {
	SessionID         string `json:"session_id" jsonschema:"輸入卡要顯示在哪個 session 的聊天（通常是你自己的 session_id）"`
	SecretID          string `json:"secret_id" jsonschema:"這份密文的名稱，例如 sudo-main；之後 run_with_secret 用同一個 id"`
	Description       string `json:"description,omitempty" jsonschema:"顯示在輸入卡上，說明要什麼、做什麼用"`
	DefaultTTLSeconds int    `json:"default_ttl_seconds,omitempty" jsonschema:"輸入卡預設的存活秒數，使用者可改；上限 86400"`
	FromSessionID     string `json:"from_session_id,omitempty" jsonschema:"你自己的 session_id，顯示在卡片上供使用者辨識請求者；省略時用 session_id"`
}

func (d *deps) requireSession(sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("session_id 不可為空")
	}
	if _, err := d.db.GetSession(sessionID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("找不到 session %s", sessionID)
		}
		return err
	}
	return d.requireWritableSession(sessionID) // agent 已停用的 session 收不到提交，卡片會永遠卡住
}

// requestSecret 不阻塞：回 stored／pending／cancelled／expired，pending 時用同一工具輪詢。
func (d *deps) requestSecret(_ context.Context, _ *gomcp.CallToolRequest, in requestSecretIn) (*gomcp.CallToolResult, ws.SecretRequestResult, error) {
	if err := d.requireSession(in.SessionID); err != nil {
		return nil, ws.SecretRequestResult{}, err
	}
	requester := strings.TrimSpace(in.FromSessionID)
	if requester == "" {
		requester = in.SessionID
	}
	res, err := ws.RequestSecret(in.SessionID, requester, in.SecretID, in.Description, in.DefaultTTLSeconds)
	return nil, res, err
}

// --- list_secrets / revoke_secret / revoke_all_secrets ---

type listSecretsOut struct {
	Secrets []vault.Info `json:"secrets"`
}

func (d *deps) listSecrets(_ context.Context, _ *gomcp.CallToolRequest, _ struct{}) (*gomcp.CallToolResult, listSecretsOut, error) {
	return nil, listSecretsOut{Secrets: ws.SecretVault().List()}, nil
}

type revokeSecretIn struct {
	SecretID string `json:"secret_id"`
}

func (d *deps) revokeSecret(_ context.Context, _ *gomcp.CallToolRequest, in revokeSecretIn) (*gomcp.CallToolResult, okOut, error) {
	if !ws.SecretVault().Revoke(in.SecretID) {
		return nil, okOut{}, fmt.Errorf("找不到密文 %s", in.SecretID)
	}
	return nil, okOut{OK: true}, nil
}

type revokeAllOut struct {
	Revoked int `json:"revoked"`
}

func (d *deps) revokeAllSecrets(_ context.Context, _ *gomcp.CallToolRequest, _ struct{}) (*gomcp.CallToolResult, revokeAllOut, error) {
	return nil, revokeAllOut{Revoked: ws.SecretVault().RevokeAll()}, nil
}

// --- run_with_secret ---

type runWithSecretIn struct {
	SessionID      string   `json:"session_id" jsonschema:"預設工作目錄取自這個 session"`
	SecretID       string   `json:"secret_id"`
	Executable     string   `json:"executable" jsonschema:"可執行檔；不經 shell 直接啟動，所以不能用管線、重導向或 && 串接"`
	Args           []string `json:"args,omitempty" jsonschema:"引數陣列，每個元素原樣傳給可執行檔（不經 shell 解析）；不要把密文放在這裡"`
	EnvVar         string   `json:"env_var,omitempty" jsonschema:"用這個環境變數名稱注入密文；與 stdin 恰選其一"`
	Stdin          bool     `json:"stdin,omitempty" jsonschema:"把密文加換行從標準輸入餵入（例如 sudo -S）；與 env_var 恰選其一"`
	Workdir        string   `json:"workdir,omitempty" jsonschema:"工作目錄，預設為 session 的工作目錄"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty" jsonschema:"預設 60、上限 600"`
	Description    string   `json:"description,omitempty" jsonschema:"用一句白話說明這個指令要做什麼、為什麼需要密文，顯示在核准卡上"`
	ApprovalID     string   `json:"approval_id,omitempty" jsonschema:"需要使用者核准：第一次回 approval_pending 與 approval_id，使用者核准後帶相同指令與此 id 重呼叫"`
}

type runWithSecretOut struct {
	Status     string `json:"status" jsonschema:"completed／timed_out／approval_pending／denied／secret_required"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	Stdout     string `json:"stdout,omitempty"`
	Stderr     string `json:"stderr,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
	Message    string `json:"message,omitempty"`
}

func (d *deps) runWithSecret(ctx context.Context, _ *gomcp.CallToolRequest, in runWithSecretIn) (*gomcp.CallToolResult, runWithSecretOut, error) {
	if strings.TrimSpace(in.SecretID) == "" || strings.TrimSpace(in.Executable) == "" {
		return nil, runWithSecretOut{}, errors.New("secret_id 與 executable 不可為空")
	}
	if (in.EnvVar != "") == in.Stdin {
		return nil, runWithSecretOut{}, errors.New("env_var 與 stdin 必須恰選其一")
	}
	if in.EnvVar != "" && !envNameRe.MatchString(in.EnvVar) {
		return nil, runWithSecretOut{}, errors.New("env_var 不是有效的環境變數名稱")
	}
	if err := d.requireSession(in.SessionID); err != nil {
		return nil, runWithSecretOut{}, err
	}
	workdir, err := d.secretWorkdir(in)
	if err != nil {
		return nil, runWithSecretOut{}, err
	}
	if _, ok := ws.SecretVault().Info(in.SecretID); !ok {
		return nil, secretRequired(), nil
	}
	// 找不到執行檔就在這裡擋掉：往下會扣用單次密文與一次性核准。
	exePath, err := findExecutable(in.Executable, workdir)
	if err != nil {
		return nil, runWithSecretOut{}, err
	}

	injection := "stdin"
	if in.EnvVar != "" {
		injection = "env:" + in.EnvVar
	}
	scope, label := approvalScope(in.Executable, exePath, in.Args, workdir)
	spec := ws.CommandSpec{
		SecretID: in.SecretID, Executable: in.Executable, Args: in.Args, Injection: injection, WorkDir: workdir,
		Scope: scope, ScopeLabel: label, Purpose: strings.TrimSpace(in.Description),
	}
	res, known := ws.CommandApproval(in.SessionID, spec, in.ApprovalID)
	if !known {
		safe, review := d.reviewSecret(ctx, in, exePath, workdir)
		if safe {
			return runSecretCommand(ctx, in, workdir)
		}
		spec.Review = review
		res = ws.RequestCommandApproval(in.SessionID, spec, in.ApprovalID)
	}
	switch res.Status {
	case "approval_pending":
		return nil, runWithSecretOut{Status: "approval_pending", ApprovalID: res.ApprovalID,
			Message: "獨立審查無法確認安全，或使用者沒有開自動審查，需要使用者在聊天的核准卡按核准；核准後用相同指令與 approval_id 再呼叫一次"}, nil
	case "busy":
		return nil, runWithSecretOut{}, errors.New("待核准的指令過多，請先處理聊天裡的核准卡")
	case "denied":
		return nil, runWithSecretOut{Status: "denied", Message: "使用者拒絕或核准已逾時"}, nil
	}
	return runSecretCommand(ctx, in, workdir)
}

// findExecutable 依啟動時的規則找執行檔：帶路徑的相對名稱以 workdir 為準，其餘查 PATH。
func findExecutable(name, workdir string) (string, error) {
	path := name
	if filepath.Base(name) != name {
		path = inDir(workdir, name)
	}
	found, err := exec.LookPath(path)
	if err != nil {
		return "", fmt.Errorf("找不到可執行的 %s", filepath.Base(name))
	}
	return found, nil
}

func secretRequired() runWithSecretOut {
	return runWithSecretOut{Status: "secret_required", Message: "密文不存在或已過期，請先呼叫 request_secret 並輪詢到 stored"}
}

func (d *deps) secretWorkdir(in runWithSecretIn) (string, error) {
	dir := strings.TrimSpace(in.Workdir)
	if dir == "" {
		s, err := d.db.GetSession(in.SessionID)
		if err != nil {
			return "", err
		}
		dir = s.WorkDir
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("工作目錄不存在或不是目錄: %s", dir)
	}
	return dir, nil
}

// runSecretCommand 用密文啟動行程。Use 會計一次使用；單次密文在 fn 執行前就已移出庫，
// 所以遮罩要把這份副本（secret）也算進去。
func runSecretCommand(ctx context.Context, in runWithSecretIn, workdir string) (*gomcp.CallToolResult, runWithSecretOut, error) {
	timeout := time.Duration(in.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = defaultSecretRunTimeout
	}
	timeout = min(timeout, maxSecretRunTimeout)

	v := ws.SecretVault()
	var out runWithSecretOut
	err := v.Use(in.SecretID, func(secret []byte) error {
		opts := shell.DirectOptions{
			Executable: in.Executable, Args: in.Args, Dir: workdir, Timeout: timeout, MaxOutput: maxSecretRunOutput,
		}
		if in.EnvVar != "" {
			opts.Env = []string{in.EnvVar + "=" + string(secret)}
		} else {
			opts.Stdin = secret
		}
		res, runErr := shell.RunDirect(ctx, opts)
		if runErr != nil && res == nil {
			return errors.New(v.Redact(runErr.Error(), secret))
		}
		so, sc := v.RedactCut(res.Stdout, maxSecretRunOutput, res.StdoutCut, secret)
		se, ec := v.RedactCut(res.Stderr, maxSecretRunOutput, res.StderrCut, secret)
		out = runWithSecretOut{Status: "completed", ExitCode: &res.ExitCode, Stdout: so, Stderr: se, Truncated: sc || ec}
		if res.TimedOut {
			out.Status = "timed_out"
		}
		if runErr != nil {
			out.Message = v.Redact(runErr.Error(), secret)
		}
		return nil
	})
	switch {
	case errors.Is(err, vault.ErrNotFound):
		return nil, secretRequired(), nil
	case err != nil:
		return nil, runWithSecretOut{}, err
	}
	return nil, out, nil
}

func registerSecretTools(s *gomcp.Server, d *deps) {
	gomcp.AddTool(s, &gomcp.Tool{Name: "request_secret", Description: "向使用者要一份密碼或 token，不經聊天內容。非阻塞：status 為 pending 時使用者還沒輸入，請稍後用同一個工具輪詢；stored 才可用 run_with_secret；cancelled／expired 只回報一次，代表使用者拒絕或沒回應，不要連續重問。結果永遠不含密文值。送出卡片後可以結束這一輪、不必空等：使用者操作完，伺服器會自動以「[系統通知]」訊息喚醒你"}, d.requestSecret)
	gomcp.AddTool(s, &gomcp.Tool{Name: "run_with_secret", Description: "用已儲存的密文在本機直接啟動指令（不經 shell），密文只經 env_var 或 stdin 注入，輸出會先遮罩再回傳。執行前會先自動審查，看得出安全就直接執行；所以腳本請寫成檔案、內容完整，不要引用審查看不到的檔案。審查不確定時才要使用者核准：先回 approval_pending，核准後帶相同指令與 approval_id 再呼叫。請用 description 寫一句白話說明。預設逾時 60 秒、上限 600 秒。回 approval_pending 後可結束這一輪，使用者核准時會收到「[系統通知]」"}, d.runWithSecret)
	gomcp.AddTool(s, &gomcp.Tool{Name: "list_secrets", Description: "列出目前有效密文的 id、描述、剩餘秒數與使用次數；不含密文值"}, d.listSecrets)
	gomcp.AddTool(s, &gomcp.Tool{Name: "revoke_secret", Description: "立即清除一份密文；id 不存在時回錯誤"}, d.revokeSecret)
	gomcp.AddTool(s, &gomcp.Tool{Name: "revoke_all_secrets", Description: "立即清除全部密文，回傳清除筆數"}, d.revokeAllSecrets)
}
