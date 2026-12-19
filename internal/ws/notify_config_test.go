package ws

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
)

// 設定頁改通知後，已開著的連線下一次發通知就用新設定。
func TestNotifyConfigReadsLiveSettings(t *testing.T) {
	cur := tg.NotifyConfig{OnError: true, ErrorPreviewLen: 300, PromptPreviewLen: 120}
	h := &wsConn{notifyCfg: tg.NotifyConfig{OnCancel: true}}
	WithNotifyConfig(func() tg.NotifyConfig { return cur })(&h.ho)
	if got := h.notifyConfig(); !got.OnError || got.OnCancel || got.ErrorPreviewLen != 300 {
		t.Fatalf("應讀即時設定：%+v", got)
	}
	cur = tg.NotifyConfig{OnCancel: true}
	if got := h.notifyConfig(); !got.OnCancel || got.ErrorPreviewLen != 800 || got.PromptPreviewLen != 120 {
		t.Fatalf("改設定後應套用並補預設長度：%+v", got)
	}
	if got := (&wsConn{notifyCfg: tg.NotifyConfig{OnShellError: true}}).notifyConfig(); !got.OnShellError {
		t.Fatalf("沒有即時設定時沿用建立連線時的值：%+v", got)
	}
}
