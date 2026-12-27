package api_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestSPAFallbackAndPublicVersion(t *testing.T) {
	c, _ := setupEnv(t)
	for _, p := range []string{"/", "/login", "/dashboard", "/templates/builder", "/index.html"} {
		req, err := http.NewRequest(http.MethodGet, c.base+p, nil)
		if err != nil {
			t.Fatal(err)
		}
		client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s expected 200 without redirect, got %d Location=%s body=%s", p, resp.StatusCode, resp.Header.Get("Location"), string(body))
		}
		if !strings.Contains(resp.Header.Get("Content-Type"), "text/html") || !strings.Contains(string(body), `<div id="root">`) {
			t.Fatalf("GET %s did not return SPA HTML: status=%d ctype=%s", p, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
	// 带扩展名的未知静态资源不能伪装为 HTML
	reqMissing, _ := http.NewRequest(http.MethodGet, c.base+"/assets/not-found.js", nil)
	respMissing, err := http.DefaultClient.Do(reqMissing)
	if err != nil {
		t.Fatal(err)
	}
	respMissing.Body.Close()
	if respMissing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing asset expected 404, got %d", respMissing.StatusCode)
	}
	code, body := c.do("GET", "/version", "", nil)
	if code != http.StatusOK || body["chrome_baseline"] != "Blink/V8 M82" {
		t.Fatalf("public /api/v1/version failed: %d %v", code, body)
	}
}
