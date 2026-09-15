package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncSitesRoute(t *testing.T) {
	a, r := testApp(t)
	expect(t, request(t, r, "POST", "/api/sites/sync", nil, nil), 401)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	login := request(t, r, "POST", "/api/auth/login", credentials, nil)
	expect(t, login, 200)
	cookie := login.Result().Cookies()[0]
	if err := os.WriteFile(filepath.Join(a.Config.Nginx.ConfigDir, "example.com.conf"), []byte("server { listen 80; server_name example.com; return 302 https://target.com; }"), 0600); err != nil {
		t.Fatal(err)
	}
	w := request(t, r, "POST", "/api/sites/sync", nil, cookie)
	expect(t, w, 200)
	if !strings.Contains(w.Body.String(), `"imported":1`) {
		t.Fatal(w.Body.String())
	}
	w = request(t, r, "GET", "/api/sites", nil, cookie)
	expect(t, w, 200)
	if !strings.Contains(w.Body.String(), `"primary_domain":"example.com"`) {
		t.Fatal(w.Body.String())
	}
	w = request(t, r, "GET", "/api/audit-logs", nil, cookie)
	expect(t, w, 200)
	if !strings.Contains(w.Body.String(), "SYNC_SITES") {
		t.Fatal(w.Body.String())
	}
}
