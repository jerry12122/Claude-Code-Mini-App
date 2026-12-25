package tg

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testToken = "123456789:secret-token-value"

func useAPI(t *testing.T, url string) {
	t.Helper()
	old := apiBase
	apiBase = url
	t.Cleanup(func() { apiBase = old })
}

func TestSendDocument(t *testing.T) {
	var path, chat, caption, name, body string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		path, chat, caption = r.URL.Path, r.FormValue("chat_id"), r.FormValue("caption")
		f, h, err := r.FormFile("document")
		if err != nil {
			t.Error(err)
			return
		}
		data, _ := io.ReadAll(f)
		name, body = h.Filename, string(data)
	}))
	defer srv.Close()
	useAPI(t, srv.URL)

	if err := SendDocument(testToken, 42, "報告 v2.pdf", []byte("PDF"), "給你"); err != nil {
		t.Fatal(err)
	}
	if path != "/bot"+testToken+"/sendDocument" || chat != "42" || caption != "給你" || name != "報告 v2.pdf" || body != "PDF" {
		t.Fatalf("path=%s chat=%s caption=%s name=%s body=%s", path, chat, caption, name, body)
	}
}

func TestSendErrorsHideBotToken(t *testing.T) {
	// 伺服器回的內容就算把 token 抄回來也要遮掉。
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden "+r.URL.Path, http.StatusForbidden)
	}))
	defer echo.Close()
	dead := httptest.NewServer(nil)
	dead.Close()
	for name, url := range map[string]string{"非 200": echo.URL, "連不上": dead.URL} {
		useAPI(t, url)
		for _, err := range []error{SendDocument(testToken, 42, "a.txt", []byte("x"), ""), Notify(testToken, 42, "hi")} {
			if err == nil || strings.Contains(err.Error(), testToken) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}
