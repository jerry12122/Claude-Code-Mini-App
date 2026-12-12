package vault

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeClock 讓測試能推進時間而不真的等待。
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTest() (*Vault, *fakeClock) {
	c := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	v := New()
	v.now = c.now
	return v, c
}

func TestPutLifetimeValidation(t *testing.T) {
	cases := []struct {
		ttl int
		ok  bool
	}{{300, true}, {1, true}, {0, false}, {-5, false}}
	for _, tc := range cases {
		v, _ := newTest()
		err := v.Put("tok", "", []byte("hunter2"), tc.ttl, 0)
		if (err == nil) != tc.ok {
			t.Fatalf("ttl=%d err=%v 預期 ok=%v", tc.ttl, err, tc.ok)
		}
		if !tc.ok {
			if !errors.Is(err, ErrBadTTL) {
				t.Fatalf("ttl=%d 應回 ErrBadTTL，得到 %v", tc.ttl, err)
			}
			if len(v.List()) != 0 {
				t.Fatalf("被拒絕的 ttl=%d 不應存入任何東西", tc.ttl)
			}
		}
	}
}

func TestPutRejectsEmptyAndOversize(t *testing.T) {
	v, _ := newTest()
	if err := v.Put("a", "", nil, 60, 0); !errors.Is(err, ErrBadValue) {
		t.Fatalf("空值應被拒絕: %v", err)
	}
	if err := v.Put("a", "", make([]byte, MaxSecretBytes+1), 60, 0); !errors.Is(err, ErrBadValue) {
		t.Fatalf("超長應被拒絕: %v", err)
	}
	if err := v.Put("a", "", make([]byte, MaxSecretBytes), 60, 0); err != nil {
		t.Fatalf("剛好上限應可存: %v", err)
	}
}

func TestExpiredIsUnusableEvenBeforeSweep(t *testing.T) {
	v, c := newTest()
	if err := v.Put("tok", "", []byte("hunter2"), 60, 0); err != nil {
		t.Fatal(err)
	}
	c.advance(61 * time.Second)
	// 清理尚未跑：讀、用、列都必須視為不存在。
	if _, ok := v.Info("tok"); ok {
		t.Fatal("過期後 Info 不應找得到")
	}
	if err := v.Use("tok", func([]byte) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("過期後 Use 應 not found，得到 %v", err)
	}
	if n := len(v.List()); n != 0 {
		t.Fatalf("過期後清單應為空，得到 %d", n)
	}
}

func TestSweepZeroesExpiredBytes(t *testing.T) {
	v, c := newTest()
	if err := v.Put("tok", "", []byte("hunter2"), 10, 0); err != nil {
		t.Fatal(err)
	}
	buf := v.items["tok"].buf // 測試保留底層切片，確認清零發生在原記憶體
	c.advance(11 * time.Second)
	v.Sweep()
	if len(v.items) != 0 {
		t.Fatal("Sweep 後應移除過期項目")
	}
	for i, b := range buf {
		if b != 0 {
			t.Fatalf("底層位元組 %d 未清零", i)
		}
	}
}

func TestResetLifetime(t *testing.T) {
	v, c := newTest()
	if err := v.Put("tok", "", []byte("x"), 100, 0); err != nil {
		t.Fatal(err)
	}
	c.advance(90 * time.Second) // 剩 10 秒
	if err := v.Reset("tok", 300); err != nil {
		t.Fatal(err)
	}
	info, _ := v.Info("tok")
	if info.RemainingSeconds != 300 || info.TTLSeconds != 300 {
		t.Fatalf("重設後應剩 300，得到 %+v", info)
	}
	if err := v.Reset("tok", 0); !errors.Is(err, ErrBadTTL) {
		t.Fatalf("重設為 0 應被拒絕: %v", err)
	}
	if err := v.Reset("nope", 5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未知 id 重設應 not found: %v", err)
	}
}

func TestSingleUse(t *testing.T) {
	v, _ := newTest()
	if err := v.Put("tok", "", []byte("hunter2"), 60, 1); err != nil {
		t.Fatal(err)
	}
	buf := v.items["tok"].buf
	var got string
	if err := v.Use("tok", func(s []byte) error { got = string(s); return nil }); err != nil {
		t.Fatal(err)
	}
	if got != "hunter2" {
		t.Fatalf("第一次使用應拿到密文，得到 %q", got)
	}
	if err := v.Use("tok", func([]byte) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("第二次應 not found，得到 %v", err)
	}
	for _, b := range buf {
		if b != 0 {
			t.Fatal("單次使用後底層位元組應清零")
		}
	}
}

func TestMultiUseCountsAndPassesCopy(t *testing.T) {
	v, _ := newTest()
	if err := v.Put("tok", "", []byte("hunter2"), 60, 0); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := v.Use("tok", func(s []byte) error { s[0] = 'X'; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	var got string
	_ = v.Use("tok", func(s []byte) error { got = string(s); return nil })
	if got != "hunter2" {
		t.Fatalf("fn 改動副本不應影響庫內密文，得到 %q", got)
	}
	info, _ := v.Info("tok")
	if info.UseCount != 4 {
		t.Fatalf("使用次數應為 4，得到 %d", info.UseCount)
	}
}

func TestRevoke(t *testing.T) {
	v, _ := newTest()
	for _, id := range []string{"a", "b", "c"} {
		if err := v.Put(id, "", []byte("v-"+id), 60, 0); err != nil {
			t.Fatal(err)
		}
	}
	if !v.Revoke("a") || v.Revoke("a") {
		t.Fatal("Revoke 第一次應 true、第二次 false")
	}
	if n := v.RevokeAll(); n != 2 {
		t.Fatalf("RevokeAll 應回報 2，得到 %d", n)
	}
	if len(v.List()) != 0 {
		t.Fatal("全部撤銷後清單應為空")
	}
}

func TestListNeverContainsValue(t *testing.T) {
	v, _ := newTest()
	if err := v.Put("tok", "GitHub token", []byte("hunter2"), 60, 1); err != nil {
		t.Fatal(err)
	}
	infos := v.List()
	if len(infos) != 1 {
		t.Fatalf("清單筆數 %d", len(infos))
	}
	in := infos[0]
	if in.ID != "tok" || in.Description != "GitHub token" || in.RemainingSeconds != 60 || in.MaxUses != 1 || in.UseCount != 0 {
		t.Fatalf("欄位不符: %+v", in)
	}
	// 用 %+v 與 %#v 兩種格式化各看一遍，確認沒有任何路徑帶出密文。
	for _, s := range []string{fmtAny(infos), fmtAny(in)} {
		if strings.Contains(s, "hunter2") {
			t.Fatalf("清單輸出含密文: %s", s)
		}
	}
}

func TestPutProtectionFailureStillWorks(t *testing.T) {
	v, _ := newTest()
	fail := errors.New("boom")
	v.g = guard{
		lock:   func([]byte) error { return fail },
		seal:   func([]byte) error { return fail },
		open:   func([]byte) error { return fail },
		unlock: func([]byte) {},
	}
	if err := v.Put("tok", "", []byte("hunter2"), 60, 0); err != nil {
		t.Fatalf("保護失敗不應阻擋儲存: %v", err)
	}
	var got string
	if err := v.Use("tok", func(s []byte) error { got = string(s); return nil }); err != nil || got != "hunter2" {
		t.Fatalf("保護失敗仍應可用: %q %v", got, err)
	}
	buf := v.items["tok"].buf
	v.Revoke("tok")
	for _, b := range buf {
		if b != 0 {
			t.Fatal("保護失敗時仍應清零")
		}
	}
}

func TestRedact(t *testing.T) {
	cases := []struct {
		name, text string
		secrets    []string
		want       string
	}{
		{"重疊取長者", "login password123 or pass", []string{"pass", "password123"}, "login [REDACTED] or [REDACTED]"},
		{"無密文原樣回傳", "nothing here", []string{"hunter2"}, "nothing here"},
		{"多次出現", "hunter2 hunter2", []string{"hunter2"}, "[REDACTED] [REDACTED]"},
		{"空密文被忽略", "abc", []string{""}, "abc"},
	}
	for _, tc := range cases {
		var sec [][]byte
		for _, s := range tc.secrets {
			sec = append(sec, []byte(s))
		}
		if got := Redact(tc.text, sec...); got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestRedactCut(t *testing.T) {
	sec := []byte("hunter2")
	// 擷取端已截斷在 hunt：結尾的密文前綴必須被捨棄。
	out, trunc := RedactCut("password is hunt", 1024, true, sec)
	if out != "password is " || !trunc {
		t.Fatalf("got %q trunc=%v", out, trunc)
	}
	// 先遮罩再截斷：密文已被標記取代，截在標記中間不洩漏任何密文。
	out, trunc = RedactCut("abcdefghunter2xyz", 10, false, sec)
	if out != "abcdefg[RE" || !trunc {
		t.Fatalf("got %q trunc=%v", out, trunc)
	}
	// 未被完整遮罩的密文前綴出現在截斷點時要被捨棄（這裡的密文是另一組字串）。
	out, trunc = RedactCut("zzzzzzhunteQ-and-more", 10, false, sec)
	if out != "zzzzzz" || !trunc {
		t.Fatalf("got %q trunc=%v", out, trunc)
	}
	// 完整輸出自然以 hunt 結尾不是洩漏，保持原樣。
	out, trunc = RedactCut("it was hunt", 1024, false, sec)
	if out != "it was hunt" || trunc {
		t.Fatalf("未截斷不應修改: %q trunc=%v", out, trunc)
	}
	// 先遮罩再截斷：完整密文被換成標記，不受截斷位置影響。
	out, _ = RedactCut("xhunter2", 3, false, sec)
	if strings.Contains(out, "hunter2") {
		t.Fatalf("洩漏: %q", out)
	}
	// 截斷點落在多位元組字元中間時要退回字元邊界。
	out, _ = RedactCut("你好世界", 4, false, sec)
	if out != "你" {
		t.Fatalf("應退到字元邊界，得到 %q", out)
	}
}

func TestVaultRedactCoversStoredAndExtra(t *testing.T) {
	v, _ := newTest()
	if err := v.Put("a", "", []byte("alpha-secret"), 60, 0); err != nil {
		t.Fatal(err)
	}
	got := v.Redact("x alpha-secret y once-used z", []byte("once-used"))
	if got != "x [REDACTED] y [REDACTED] z" {
		t.Fatalf("got %q", got)
	}
}

func fmtAny(v any) string { return fmt.Sprintf("%+v %#v", v, v) }

// 平台保護能封存時，常駐緩衝區不得是明文，且 open 後要還原；平台不支援就略過。
func TestPlatformGuardSealRoundTrip(t *testing.T) {
	g := platformGuard()
	buf := []byte("0123456789abcdef")
	want := string(buf)
	if err := g.seal(buf); err != nil {
		t.Skipf("平台不支援封存: %v", err)
	}
	if string(buf) == want {
		t.Log("此平台 seal 為 no-op（非 Windows）")
	} else if err := g.open(buf); err != nil || string(buf) != want {
		t.Fatalf("open 後未還原: %q err=%v", buf, err)
	}
}

// 密文被編碼後印出也要遮罩：Base64（三種位元組對齊）、URL-safe Base64、hex、百分比編碼。
func TestRedactEncodedForms(t *testing.T) {
	sec := []byte("hunter2-secret")
	cases := []struct{ name, text, leak string }{
		{"base64 對齊 0（含 padding）", "x aHVudGVyMi1zZWNyZXQ= y", "aHVudGVyMi1zZWNyZXQ"},
		{"base64 對齊 1", "x YWh1bnRlcjItc2VjcmV0 y", "1bnRlcjItc2VjcmV0"},
		{"base64 對齊 2", "x YWJodW50ZXIyLXNlY3JldA== y", "dW50ZXIyLXNlY3JldA"},
		{"hex", "x 68756e746572322d736563726574 y", "68756e746572322d"},
		{"hex 大寫", "x 68756E746572322D736563726574 y", "68756E746572322D"},
	}
	for _, tc := range cases {
		out := Redact(tc.text, sec)
		if strings.Contains(out, tc.leak) || !strings.Contains(out, "[REDACTED]") {
			t.Fatalf("%s: 仍洩漏 %q: %q", tc.name, tc.leak, out)
		}
	}
	if got := Redact("x aHVudGVyMi1zZWNyZXQ= y", sec); got != "x [REDACTED] y" {
		t.Fatalf("含 padding 時應整段取代，得到 %q", got)
	}
	// URL-safe Base64 與百分比編碼。
	if out := Redact("t Pj4-Pz8_ u", []byte(">>>???")); strings.Contains(out, "Pj4-Pz8_") {
		t.Fatalf("url-safe base64 洩漏: %q", out)
	}
	if out := Redact("q=p%40ss%20w%2Frd", []byte("p@ss w/rd")); strings.Contains(out, "p%40ss") {
		t.Fatalf("百分比編碼洩漏: %q", out)
	}
	// 太短的密文不展開編碼形式，避免把一般文字誤遮。
	if got := Redact("abc YWJj", []byte("abc")); got != "[REDACTED] YWJj" {
		t.Fatalf("短密文只遮字面值，得到 %q", got)
	}
}

func TestLockMemoryBestEffort(t *testing.T) {
	buf := make([]byte, 32)
	release := LockMemory(buf)
	if release == nil {
		t.Fatal("LockMemory 失敗時也要回傳可呼叫的 release")
	}
	release()
	LockMemory(nil)() // 空切片不得 panic
}
