package mcp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/media"
)

type sentDoc struct {
	chatID        int64
	name, caption string
	size          int
}

func telegramFixture(t *testing.T, users ...int64) (*deps, *db.Session, *[]sentDoc) {
	t.Helper()
	database := setupTestDB(t)
	s, err := database.CreateSession("f", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		if err := database.AddUser(u, ""); err != nil {
			t.Fatal(err)
		}
	}
	sent := &[]sentDoc{}
	d := &deps{db: database, botToken: "tok", sendDocument: func(_ string, chatID int64, name string, data []byte, caption string) error {
		*sent = append(*sent, sentDoc{chatID, name, caption, len(data)})
		return nil
	}}
	return d, s, sent
}

func writeFile(t *testing.T, path string, size int64) string {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	return path
}

func sendFile(d *deps, sessionID, path, caption string) (sendTelegramFileOut, error) {
	_, out, err := d.sendTelegramFile(context.Background(), nil, sendTelegramFileIn{SessionID: sessionID, Path: path, Caption: caption})
	return out, err
}

func TestSendTelegramFileDeliversAndRecords(t *testing.T) {
	d, s, sent := telegramFixture(t, 42)
	writeFile(t, filepath.Join(s.WorkDir, "report.pdf"), 3)

	// 相對路徑以會話工作目錄為準。
	out, err := sendFile(d, s.ID, "report.pdf", "給你")
	if err != nil || !out.OK || out.Name != "report.pdf" || out.Bytes != 3 || out.SHA256 != digestHex(make([]byte, 3)) {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	if len(*sent) != 1 || (*sent)[0] != (sentDoc{42, "report.pdf", "給你", 3}) {
		t.Fatalf("sent=%+v", *sent)
	}
	msgs, err := d.db.ListMessages(s.ID)
	if err != nil || len(msgs) != 1 || msgs[0].Role != "system" || !strings.Contains(msgs[0].Content, "report.pdf") {
		t.Fatalf("msgs=%+v err=%v", msgs, err)
	}
	if got, _ := d.db.GetSession(s.ID); got.Status != db.SessionStatusIdle {
		t.Fatalf("不可啟動 agent：%s", got.Status)
	}
}

func TestSendTelegramFileRejects(t *testing.T) {
	d, s, sent := telegramFixture(t, 42)
	ok := writeFile(t, filepath.Join(s.WorkDir, "ok.txt"), 1)
	outside := writeFile(t, filepath.Join(t.TempDir(), "secret.txt"), 1)
	cases := map[string][2]string{
		"範圍外":  {outside, ""},
		"不存在":  {filepath.Join(s.WorkDir, "nope"), ""},
		"目錄":   {s.WorkDir, ""},
		"空檔":   {writeFile(t, filepath.Join(s.WorkDir, "empty"), 0), ""},
		"超過上限": {writeFile(t, filepath.Join(s.WorkDir, "big"), maxTelegramFile+1), ""},
		"說明太長": {ok, strings.Repeat("字", 1025)},
	}
	link := filepath.Join(s.WorkDir, "link.txt")
	if err := os.Symlink(outside, link); err == nil {
		cases["連結指向範圍外"] = [2]string{link, ""}
	}
	for name, c := range cases {
		if _, err := sendFile(d, s.ID, c[0], c[1]); err == nil {
			t.Errorf("%s 應被拒絕", name)
		}
	}
	if len(*sent) != 0 {
		t.Fatalf("被拒時不可呼叫傳送：%+v", *sent)
	}
	if _, err := sendFile(d, s.ID, writeFile(t, filepath.Join(s.WorkDir, "max"), maxTelegramFile), ""); err != nil {
		t.Fatalf("剛好上限要能傳：%v", err)
	}
}

func TestSendTelegramFileRecipient(t *testing.T) {
	for name, c := range map[string]struct {
		users []int64
		def   int64
		want  int64
	}{
		"唯一使用者":      {[]int64{7}, 0, 7},
		"預設對象":       {[]int64{7, 8}, 8, 8},
		"多人沒有預設":     {[]int64{7, 8}, 0, 0},
		"預設不在白名單且多人": {[]int64{7, 8}, 9, 0},
		"沒有使用者":      {nil, 0, 0},
	} {
		d, s, sent := telegramFixture(t, c.users...)
		d.notifyUser = func() int64 { return c.def }
		_, err := sendFile(d, s.ID, writeFile(t, filepath.Join(s.WorkDir, "a"), 1), "")
		if c.want == 0 {
			if err == nil || len(*sent) != 0 {
				t.Errorf("%s 應失敗：err=%v sent=%+v", name, err, *sent)
			}
		} else if err != nil || (*sent)[0].chatID != c.want {
			t.Errorf("%s: err=%v sent=%+v", name, err, *sent)
		}
	}
}

func TestSendTelegramFileFailures(t *testing.T) {
	d, s, _ := telegramFixture(t, 42)
	path := writeFile(t, filepath.Join(s.WorkDir, "a"), 1)
	d.sendDocument = func(string, int64, string, []byte, string) error { return errors.New("HTTP 403") }
	if _, err := sendFile(d, s.ID, path, ""); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("err=%v", err)
	}
	if msgs, _ := d.db.ListMessages(s.ID); len(msgs) != 0 {
		t.Fatalf("沒送到不可留紀錄：%+v", msgs)
	}
	d.botToken = ""
	if _, err := sendFile(d, s.ID, path, ""); err == nil {
		t.Fatal("沒有 bot token 應失敗")
	}
	kiro, err := d.db.CreateSession("k", "", s.WorkDir, "default", agent.TypeKiro, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	d.botToken = "tok"
	if _, err := sendFile(d, kiro.ID, path, ""); err == nil || err.Error() != agent.DisabledReason(agent.TypeKiro) {
		t.Fatalf("kiro 唯讀：%v", err)
	}
}

func TestSendTelegramFileFromUploadArea(t *testing.T) {
	old := media.WorkspaceDir
	media.WorkspaceDir = t.TempDir()
	t.Cleanup(func() { media.WorkspaceDir = old })
	d, s, sent := telegramFixture(t, 42)
	saved, err := media.SaveUpload(s.ID, "up.txt", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sendFile(d, s.ID, saved, ""); err != nil || len(*sent) != 1 {
		t.Fatalf("err=%v sent=%+v", err, *sent)
	}
}

// 檔案已經送出：紀錄寫不進去也要回成功，免得呼叫端重送。
func TestSendTelegramFileSucceedsWhenRecordFails(t *testing.T) {
	d, s, sent := telegramFixture(t, 42)
	if _, err := d.db.Exec(`CREATE TRIGGER no_msg BEFORE INSERT ON messages BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	out, err := sendFile(d, s.ID, writeFile(t, filepath.Join(s.WorkDir, "a"), 1), "")
	if err != nil || !out.OK || len(*sent) != 1 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

// 收到的檔名是呼叫端指定的那個，不是連結指向的目標。
func TestSendTelegramFileKeepsRequestedName(t *testing.T) {
	d, s, sent := telegramFixture(t, 42)
	writeFile(t, filepath.Join(s.WorkDir, "build-123.txt"), 1)
	if err := os.Symlink("build-123.txt", filepath.Join(s.WorkDir, "latest.txt")); err != nil {
		t.Skipf("無法建立符號連結：%v", err)
	}
	if _, err := sendFile(d, s.ID, "latest.txt", ""); err != nil || (*sent)[0].name != "latest.txt" {
		t.Fatalf("err=%v sent=%+v", err, *sent)
	}
}
