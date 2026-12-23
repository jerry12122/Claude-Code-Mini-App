package codex

import (
	"context"
	"log/slog"
	"strings"
)

func readChatConfigDefaults(ctx context.Context, client *appServerClient, workDir string) (string, string) {
	var res configReadResult
	if err := client.call(ctx, appServerMethodConfigRead, configReadParams{CWD: workDir, ExcludeOrigins: true}, &res); err != nil {
		slog.Info("[codex] 讀取 config 預設模型失敗，resume 未指定時可能沿用 thread 舊值", "err", err)
		return "", ""
	}
	return strings.TrimSpace(res.Config.Model), strings.TrimSpace(res.Config.ModelReasoningEffort)
}
