package server

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestLaunchRouteRemoved(t *testing.T) {
	routes, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(routes), `/sessions/:id/launch`) {
		t.Fatal("POST /sessions/:id/launch 應已拿掉")
	}

	base := startTestServer(t, "no_auth: true\n")
	req, err := http.NewRequest(http.MethodPost, base+"/sessions/missing/launch", strings.NewReader(`{"agent_profile":"work"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("拿掉後應回 404，得到 %d %s", res.StatusCode, body)
	}
}
