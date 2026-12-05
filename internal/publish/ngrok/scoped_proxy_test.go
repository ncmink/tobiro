package ngrokconnector

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPathOnlyProxyBlocksOtherPaths(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.URL.Path)
	}))
	defer up.Close()

	proxy, err := StartLocalProxy(up.URL, "/mcp", false)
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close(t.Context())

	client := up.Client()
	req, _ := http.NewRequest(http.MethodGet, proxy.ServeAddr()+"/mcp", nil)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("/mcp status=%d", res.StatusCode)
	}

	req2, _ := http.NewRequest(http.MethodGet, proxy.ServeAddr()+"/admin", nil)
	res2, err := client.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusNotFound {
		t.Fatalf("/admin status=%d want 404", res2.StatusCode)
	}
}

func TestPathOnlyBlocksTraversal(t *testing.T) {
	if pathAllowed("/mcp/../admin", "/mcp") {
		t.Fatal("expected traversal path to be blocked")
	}
	if !pathAllowed("/mcp/foo", "/mcp") {
		t.Fatal("subpath should be allowed")
	}
}
