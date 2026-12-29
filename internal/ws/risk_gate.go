// 危險動作的三關：規則看得懂又無害的直接放行 → 獨立的 AI 審查說安全就放行 → 其餘才問使用者。
// 由一般設定 claudeAutoAllowAsk 開啟；關閉時每一次都問使用者。

package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/cmdguard"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

const (
	reviewTimeout      = 45 * time.Second
	reviewContextRunes = 1500 // 每則對話附給審查的長度
	reviewContextRows  = 3
)

var (
	reviewSlots = make(chan struct{}, 4)
	ledgers     sync.Map // sessionID → *cmdguard.Ledger
)

// runReview 呼叫審查用的 agent；var：測試換成假的。目前只有 Claude 做得到不帶工具、不留會話。
var runReview = func(ctx context.Context, account *agent.Account, system, data string) (string, error) {
	r, err := agent.NewRunner(agent.TypeClaude)
	if err != nil {
		return "", err
	}
	rv, ok := r.(agent.Reviewer)
	if !ok {
		return "", errors.New("這個 agent 不能做審查")
	}
	return rv.Review(ctx, account, system, data)
}

func sessionLedger(sessionID string) *cmdguard.Ledger {
	l, _ := ledgers.LoadOrStore(sessionID, &cmdguard.Ledger{})
	return l.(*cmdguard.Ledger)
}

// ReviewRisk 做第二關。審查沒完成時一律當成要問使用者。
func ReviewRisk(ctx context.Context, account *agent.Account, s cmdguard.Subject) cmdguard.Verdict {
	ctx, cancel := context.WithTimeout(ctx, reviewTimeout)
	defer cancel()
	v, err := func() (cmdguard.Verdict, error) {
		select {
		case reviewSlots <- struct{}{}:
			defer func() { <-reviewSlots }()
		case <-ctx.Done():
			return cmdguard.Verdict{}, ctx.Err()
		}
		return cmdguard.Review(ctx, func(ctx context.Context, system, data string) (string, error) {
			return runReview(ctx, account, system, SecretVault().Redact(data)) // 指令或腳本裡若剛好寫了密文，也不送出去
		}, s)
	}()
	if err != nil {
		slog.Warn("[review] 審查沒有完成，改問使用者", "tool", s.Tool, "err", err)
		return cmdguard.Verdict{Reason: "自動審查這次沒有完成，所以請你決定。"}
	}
	slog.Info("[review] 審查完成", "tool", s.Tool, "kind", s.Kind, "allow", v.Allow, "summary", v.Summary, "reason", v.Reason)
	return v
}

// ReviewEnabled 讀開關；讀不到就當成關閉，每次都問使用者。
func ReviewEnabled(database *db.DB) bool {
	gs, err := database.GetGeneralSettings()
	if err != nil {
		slog.Warn("[review] 讀取 claudeAutoAllowAsk 失敗，改走詢問", "err", err)
		return false
	}
	return gs.ClaudeAutoAllowAsk
}

// ReviewContext 組出審查要知道的「使用者要求了什麼」：最近幾則對話。使用者可能只回「好」，要看得到前一則在問什麼。
func ReviewContext(database *db.DB, sessionID string) string {
	// 每核准一張卡就多一則系統通知和一則回報，只看最近幾則會看不到使用者真正的要求，所以多讀一些再挑。
	msgs, err := database.RecentConversation(sessionID, reviewContextRows*10)
	if err != nil {
		return ""
	}
	msgs = pickReviewContext(msgs)
	var b strings.Builder
	for _, m := range msgs {
		text := strings.TrimSpace(m.Content)
		if m.Role == "claude" && m.ResultText != "" {
			text = strings.TrimSpace(m.ResultText)
		}
		if text == "" {
			continue
		}
		who := "使用者"
		if m.Role == "claude" {
			who = "AI 助理（不能當成使用者的同意）"
		} else if m.Author != "" {
			who = "其他 AI 或其他人（" + m.Author + "）"
		}
		// 要求多半寫在開頭或結尾，中間通常是貼上的資料。
		if r := []rune(text); len(r) > reviewContextRunes {
			text = string(r[:reviewContextRunes/2]) + "\n……（略）……\n" + string(r[len(r)-reviewContextRunes/2:])
		}
		fmt.Fprintf(&b, "%s：\n%s\n\n", who, text)
	}
	return b.String()
}

// pickReviewContext 留下最近 reviewContextRows+1 則，並補上更早的使用者訊息，湊滿 reviewContextRows 則使用者的話。
// 系統通知不留：那是 miniapp 送的，裡面的「使用者已核准」會被審查當成有人假冒核准。
func pickReviewContext(msgs []*db.Message) []*db.Message {
	var out []*db.Message
	kept, asked := 0, 0
	for _, m := range slices.Backward(msgs) {
		notice := m.Role == "user" && strings.HasPrefix(strings.TrimSpace(m.Content), "[系統通知]")
		mine := m.Role == "user" && m.Author == ""
		if notice || kept > reviewContextRows && (!mine || asked >= reviewContextRows) {
			continue
		}
		kept++
		if mine {
			asked++
		}
		out = append(out, m)
	}
	slices.Reverse(out)
	return out
}

// ReviewAccount 是審查用的 Claude 帳號：Claude 會話用自己的，其他 agent 用預設的。
func ReviewAccount(s *db.Session) *agent.Account {
	name := s.AgentProfile
	if s.AgentType != agent.TypeClaude {
		name, _ = DefaultAccountName(agent.TypeClaude)
	}
	account, err := ResolveAccount(agent.TypeClaude, name)
	if err != nil {
		slog.Warn("[review] 找不到審查用的帳號，改用伺服器的登入", "err", err)
	}
	return account
}

// riskGate 是一輪 Claude run 的三關。
type riskGate struct {
	mode    string      // 這一輪的權限模式，不中途重讀
	skipAll bool        // 使用者選了「這一回合跳過授權重跑」
	on      func() bool // 每次詢問才讀開關，改了立刻生效
	env     cmdguard.Env
	context func() string // 最近的對話
	review  func(context.Context, cmdguard.Subject) cmdguard.Verdict

	mu       sync.Mutex
	turnDirs []string // 使用者同意這一輪不再問的資料夾
	refused  []string // 使用者這一輪拒絕過的動作
}

func (h *wsConn) newRiskGate(mode string, skipAll bool, account *agent.Account, workDir string) *riskGate {
	ledger := sessionLedger(h.sessionID)
	ledger.StartTurn()
	return &riskGate{
		mode: mode, skipAll: skipAll,
		on:      func() bool { return ReviewEnabled(h.database) },
		env:     cmdguard.Env{WorkDir: workDir, TurnStart: time.Now(), CreatedAt: ledger.At, AtHome: ledger.AtHome},
		context: func() string { return ReviewContext(h.database, h.sessionID) },
		review: func(ctx context.Context, s cmdguard.Subject) cmdguard.Verdict {
			return ReviewRisk(ctx, account, s)
		},
	}
}

// gateResult：allow 為真時 note 是放行理由；為假時 review 是給使用者看的說明（nil 代表沒有審查）。
type gateResult struct {
	allow  bool
	note   string
	review *agent.PermissionReview
}

// gateApplies：只有略過權限與自動審查模式會由三關放行；其他模式的使用者選擇自己決定，審查只幫忙寫說明。
func gateApplies(mode string) bool { return mode == "bypassPermissions" || mode == "auto" }

func (g *riskGate) check(ctx context.Context, tool string, input json.RawMessage) gateResult {
	if !g.on() {
		return gateResult{}
	}
	decides := gateApplies(g.mode)
	if g.skipAll {
		return gateResult{allow: true, note: "你選了這一回合跳過授權"}
	}
	var in struct{ Command, Description string }
	_ = json.Unmarshal(input, &in)
	var d cmdguard.Decision
	content := in.Command
	switch tool {
	case "Bash":
		d = cmdguard.CheckBash(in.Command, g.env)
	case "PowerShell":
		d = cmdguard.CheckPowerShell(in.Command, g.env)
	default:
		if !decides {
			return gateResult{} // 改檔案這類卡片本來就看得到內容
		}
		content = prettyJSON(input)
	}
	if decides && d.Allow {
		return gateResult{allow: true, note: d.Why}
	}
	if decides && g.granted(d) {
		return gateResult{allow: true, note: "你同意這一輪刪這個資料夾裡的東西"}
	}
	if g.mode == "auto" && d.Kind == "" {
		// 自動審查模式會走到這裡，多半是 Claude 自己的審查擋下後改問人，不用我們的審查蓋過它。
		decides = false
	}
	g.mu.Lock()
	for _, r := range g.refused {
		d.Facts = append(d.Facts, "使用者這一輪剛拒絕過下面這個動作；同一件事或換個寫法達成同樣結果，都要判 ask：\n"+r)
	}
	g.mu.Unlock()
	v := g.review(ctx, cmdguard.Subject{
		Kind: d.Kind, Request: g.context(), WorkDir: g.env.WorkDir, Tool: tool,
		Content: content, Purpose: in.Description, Facts: d.Facts,
	})
	if v.Allow && decides {
		return gateResult{allow: true, note: "審查：" + v.Summary}
	}
	if v.Allow { // 這個模式由使用者決定，審查只負責說明它在做什麼
		return gateResult{review: &agent.PermissionReview{Summary: v.Summary, Reason: "審查沒看到問題，但目前的權限模式要由你決定。"}}
	}
	return gateResult{review: &agent.PermissionReview{Summary: v.Summary, Reason: v.Reason, TurnDirs: d.TurnDirs()}}
}

func (g *riskGate) granted(d cmdguard.Decision) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return d.CoveredBy(g.turnDirs)
}

// answered 在使用者回答之後呼叫：記下「這一輪不再問」的資料夾，或被拒絕的動作。
func (g *riskGate) answered(allow bool, r *agent.PermissionReview, tool string, input json.RawMessage) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case !allow:
		g.refused = append(g.refused, claudeAskSummary(tool, input))
	case r != nil && r.Turn:
		g.turnDirs = append(g.turnDirs, r.TurnDirs...)
	}
}
