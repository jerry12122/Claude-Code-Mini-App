package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	gomcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// Telegram Bot API 的 multipart 上傳上限。
const (
	maxTelegramFile    = 50 << 20
	maxTelegramCaption = 1024
)

type sendTelegramFileIn struct {
	SessionID string `json:"session_id" jsonschema:"檔案所屬的 session_id（通常是你自己的）"`
	Path      string `json:"path" jsonschema:"該 session 工作目錄或受控上傳區內的檔案；相對路徑以工作目錄為準"`
	Caption   string `json:"caption,omitempty" jsonschema:"附在檔案下的純文字說明，最多 1024 字"`
}

type sendTelegramFileOut struct {
	OK     bool   `json:"ok"`
	Name   string `json:"name"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func (d *deps) sendTelegramFile(_ context.Context, _ *gomcp.CallToolRequest, in sendTelegramFileIn) (*gomcp.CallToolResult, sendTelegramFileOut, error) {
	fail := func(err error) (*gomcp.CallToolResult, sendTelegramFileOut, error) {
		return nil, sendTelegramFileOut{}, err
	}
	sess, err := d.db.GetSession(strings.TrimSpace(in.SessionID))
	if err != nil {
		return fail(fmt.Errorf("session_id 不存在: %w", err))
	}
	if err := d.requireWritableSession(sess.ID); err != nil {
		return fail(err)
	}
	if d.botToken == "" {
		return fail(errors.New("沒有設定 Telegram bot token"))
	}
	if utf8.RuneCountInString(in.Caption) > maxTelegramCaption {
		return fail(fmt.Errorf("說明最多 %d 字", maxTelegramCaption))
	}
	name, data, err := readSessionFile(sess.ID, sess.WorkDir, in.Path)
	if err != nil {
		return fail(err)
	}
	chatID, err := d.fileRecipient()
	if err != nil {
		return fail(err)
	}
	send := d.sendDocument
	if send == nil {
		send = tg.SendDocument
	}
	if err := send(d.botToken, chatID, name, data, in.Caption); err != nil {
		return fail(fmt.Errorf("傳送失敗（收件人要先對 bot 按過開始）：%w", err))
	}
	// 檔案已經送出：紀錄寫不進去也回成功，免得呼叫端重送。
	note := fmt.Sprintf("📤 已傳到 Telegram：%s（%d bytes）", name, len(data))
	if id, createdAt, err := d.db.AddMessageWithID(sess.ID, "system", note, ""); err != nil {
		slog.Error("[mcp] telegram file record", "err", err)
	} else {
		_ = d.db.TouchSessionLastActive(sess.ID)
		ws.BroadcastSessionMessage(sess.ID, "message", note, "system", "", id, createdAt)
		ws.NotifySessionsChanged()
	}
	return nil, sendTelegramFileOut{OK: true, Name: name, Bytes: len(data), SHA256: digestHex(data)}, nil
}

// readSessionFile 只讀工作目錄或該會話上傳區內的一般檔案（符號連結先解析）。
func readSessionFile(sessionID, workDir, raw string) (string, []byte, error) {
	denied := errors.New("只能傳會話工作目錄或受控上傳區內的檔案")
	path := strings.TrimSpace(raw)
	if path == "" {
		return "", nil, denied
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(workDir, path)
	}
	real, err := canonicalRegular(path)
	if err != nil || (!pathInside(workDir, real) && !pathInsideUpload(sessionID, real)) {
		return "", nil, denied
	}
	f, err := os.Open(real)
	if err != nil {
		return "", nil, denied
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxTelegramFile+1))
	if err != nil {
		return "", nil, errors.New("讀取檔案失敗")
	}
	if len(data) == 0 || len(data) > maxTelegramFile {
		return "", nil, errors.New("檔案是空的或超過 50 MB")
	}
	// 檔名用呼叫端指定的，讀的是解析後的檔案。
	return filepath.Base(path), data, nil
}

// fileRecipient 由伺服器決定收件人：預設通知對象，否則白名單唯一使用者。
func (d *deps) fileRecipient() (int64, error) {
	if d.notifyUser != nil {
		if id := d.notifyUser(); id != 0 {
			if ok, err := d.db.IsUserAllowed(id); err != nil || ok {
				return id, err
			}
		}
	}
	id, err := d.db.DefaultNotifyTgIDIfSingle()
	if err == nil && id == 0 {
		err = errors.New("找不到收件人：請在設定頁指定預設通知對象")
	}
	return id, err
}
