package folderpick

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const home = "http://127.0.0.1:8080"

func msg(body string) string { return MessagePrefix + body }

func inbound(page, body string) Inbound {
	return Inbound{Message: msg(body), Window: "main", Origin: page, TopOrigin: page}
}

func TestAuthorizeAcceptsHomePage(t *testing.T) {
	for _, page := range []string{
		home + "/",
		home,
		home + "/?setup=abc", // 首次設定精靈
		home + "/#settings",
	} {
		req, err := Authorize(home, inbound(page, `{"id":3,"dir":"C:\\work"}`))
		if err != nil {
			t.Fatalf("%s: %v", page, err)
		}
		if req.ID != 3 || req.Dir != `C:\work` {
			t.Fatalf("%s: got %+v", page, req)
		}
	}
}

func TestAuthorizeRejectsOtherSources(t *testing.T) {
	body := `{"id":1,"dir":""}`
	cases := map[string]Inbound{
		"other window": {Message: msg(body), Window: "popup", Origin: home + "/", TopOrigin: home + "/"},
		"subframe":     {Message: msg(body), Window: "main", Origin: home + "/", TopOrigin: home + "/other"},
		"share page":   inbound(home+"/share/tok", body),
		"other host":   inbound("http://127.0.0.1:9090/", body),
		"other scheme": inbound("https://127.0.0.1:8080/", body),
		"userinfo":     inbound("http://u:p@127.0.0.1:8080/", body),
		"empty origin": inbound("", body),
	}
	for name, in := range cases {
		if _, err := Authorize(home, in); !errors.Is(err, ErrUntrusted) {
			t.Errorf("%s: err = %v, want ErrUntrusted", name, err)
		}
	}
	if _, err := Authorize("::bad", inbound(home+"/", body)); !errors.Is(err, ErrUntrusted) {
		t.Errorf("bad home: err = %v", err)
	}
}

func TestAuthorizeRejectsBadRequests(t *testing.T) {
	page := home + "/"
	cases := map[string]Inbound{
		"no prefix":     {Message: `{"id":1}`, Window: "main", Origin: page, TopOrigin: page},
		"not json":      inbound(page, `nope`),
		"zero id":       inbound(page, `{"id":0}`),
		"negative id":   inbound(page, `{"id":-1}`),
		"unknown field": inbound(page, `{"id":1,"cmd":"x"}`),
		"trailing json": inbound(page, `{"id":1}{"id":2}`),
		"dir too long":  inbound(page, `{"id":1,"dir":"`+strings.Repeat("a", maxDirBytes+1)+`"}`),
		"too long":      inbound(page, `{"id":1,"dir":"`+strings.Repeat("a", maxMessageBytes)+`"}`),
	}
	for name, in := range cases {
		if _, err := Authorize(home, in); !errors.Is(err, ErrBadRequest) {
			t.Errorf("%s: err = %v, want ErrBadRequest", name, err)
		}
	}
}

func TestInitialDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := InitialDir("  " + dir + "  "); got != filepath.Clean(dir) {
		t.Errorf("existing dir: got %q", got)
	}
	for _, in := range []string{"", "relative/path", file, filepath.Join(dir, "missing")} {
		if got := InitialDir(in); got != "" {
			t.Errorf("InitialDir(%q) = %q, want empty", in, got)
		}
	}
	if h, err := os.UserHomeDir(); err == nil {
		if got := InitialDir("~"); got != filepath.Clean(h) {
			t.Errorf("~: got %q want %q", got, h)
		}
	}
}

type recorder struct {
	mu      sync.Mutex
	results []Result
}

func (r *recorder) deliver(res Result) {
	r.mu.Lock()
	r.results = append(r.results, res)
	r.mu.Unlock()
}

func (r *recorder) last(t *testing.T) Result {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.results) == 0 {
		t.Fatal("no result delivered")
	}
	return r.results[len(r.results)-1]
}

func TestPickerResults(t *testing.T) {
	page := home + "/"
	dir := t.TempDir()
	cases := []struct {
		name string
		path string
		err  error
		want Result
	}{
		{"picked", `D:\proj`, nil, Result{ID: 7, Status: StatusPicked, Path: `D:\proj`}},
		{"cancelled", "", ErrCancelled, Result{ID: 7, Status: StatusCancelled}},
		{"empty path", "", nil, Result{ID: 7, Status: StatusCancelled}},
		{"failure", "", errors.New("boom"), Result{ID: 7, Status: StatusError}},
	}
	for _, tc := range cases {
		rec := &recorder{}
		var gotDir string
		p := New(func() string { return home }, func(d string) (string, error) {
			gotDir = d
			return tc.path, tc.err
		}, rec.deliver)
		err := p.Handle(inbound(page, `{"id":7,"dir":`+jsonString(dir)+`}`))
		if (err != nil) != (tc.want.Status == StatusError) {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if got := rec.last(t); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v want %+v", tc.name, got, tc.want)
		}
		if gotDir != filepath.Clean(dir) {
			t.Errorf("%s: initial dir %q", tc.name, gotDir)
		}
	}
}

func TestPickerRejectedMessageOpensNothing(t *testing.T) {
	rec := &recorder{}
	opened := false
	p := New(func() string { return home }, func(string) (string, error) { opened = true; return "x", nil }, rec.deliver)
	if err := p.Handle(inbound(home+"/share/x", `{"id":1}`)); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("err = %v", err)
	}
	if opened || len(rec.results) != 0 {
		t.Fatal("rejected message must not open a dialog or reply")
	}
}

func TestPickerBusyWhileOpen(t *testing.T) {
	rec := &recorder{}
	release := make(chan struct{})
	entered := make(chan struct{})
	p := New(func() string { return home }, func(string) (string, error) {
		close(entered)
		<-release
		return "C:\\a", nil
	}, rec.deliver)
	done := make(chan struct{})
	go func() { _ = p.Handle(inbound(home+"/", `{"id":1}`)); close(done) }()
	<-entered
	if err := p.Handle(inbound(home+"/", `{"id":2}`)); err != nil {
		t.Fatal(err)
	}
	if got := rec.last(t); !reflect.DeepEqual(got, Result{ID: 2, Status: StatusBusy}) {
		t.Fatalf("second request: %+v", got)
	}
	close(release)
	<-done
	if got := rec.last(t); !reflect.DeepEqual(got, Result{ID: 1, Status: StatusPicked, Path: "C:\\a"}) {
		t.Fatalf("first request: %+v", got)
	}
	// 視窗關掉後可以再開。
	p.show = func(string) (string, error) { return "", ErrCancelled }
	_ = p.Handle(inbound(home+"/", `{"id":3}`))
	if got := rec.last(t); got.Status != StatusCancelled {
		t.Fatalf("after close: %+v", got)
	}
}

func TestScripts(t *testing.T) {
	s := BridgeScript(home)
	for _, want := range []string{`"http://127.0.0.1:8080"`, `location.pathname !== "/"`, "window.top !== window", "pick-folder:", "desktop-folder-bridge"} {
		if !strings.Contains(s, want) {
			t.Errorf("BridgeScript missing %q", want)
		}
	}
	r := ResultScript(Result{ID: 2, Status: StatusPicked, Path: `C:\a</script>"`})
	if !strings.Contains(r, "desktop-folder-picked") || strings.Contains(r, "</script>") {
		t.Errorf("ResultScript not escaped: %s", r)
	}
}

func jsonString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
