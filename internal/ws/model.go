package ws

import (
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/model"
)

// sessionModelPayload 決定 header 顯示的 model：CLI 回報過的優先，否則依下拉選擇、cli_extra_args、
// 設定檔推論（與執行時的優先序一致）。換 model 時 db.UpdateModel 會清掉舊的回報。
func sessionModelPayload(sess *db.Session) *model.Payload {
	if sess == nil {
		return nil
	}
	agentType := sess.AgentType
	if agentType == "" {
		agentType = agent.TypeClaude
	}
	// 舊版也會把推論值寫進 ActiveModel，只有來源是 CLI 回報的才可信。
	if m := strings.TrimSpace(sess.ActiveModel); m != "" && sess.ActiveModelSource == string(model.SourceInitEvent) {
		return &model.Payload{DisplayText: m, Source: sess.ActiveModelSource, UpdatedAt: sess.ActiveModelAt}
	}
	args := sess.CliExtraArgs
	if m := strings.TrimSpace(sess.Model); m != "" {
		args = []string{"--model", m}
	}
	// 帳號已刪除時 acct 為 nil；那個會話本來就不能再執行。
	acct, _ := ResolveAccount(agentType, sess.AgentProfile)
	info := model.ResolveForSession(agentType, args, acct)
	if info.DisplayText == "—" {
		return nil
	}
	p := info.ToPayload()
	return &p
}

func persistModelUpdate(database *db.DB, sessionID string, snap *agent.ModelSnapshot) model.Payload {
	if snap == nil || snap.DisplayText == "" || snap.DisplayText == "—" {
		return model.Payload{}
	}
	modelName := snap.Model
	if modelName == "" {
		modelName = snap.DisplayText
	}
	_ = database.UpdateSessionActiveModel(sessionID, modelName, snap.Source)
	return model.Payload{
		DisplayText: snap.DisplayText,
		Source:      snap.Source,
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	}
}
