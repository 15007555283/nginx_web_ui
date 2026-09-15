package api

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCSRFAndLimits(t *testing.T) {
	_, r := testApp(t)
	for _, tc := range []struct {
		origin, header string
		want           int
	}{{"https://evil.test", "nginx-web-ui", 403}, {"", "", 403}, {"http://example.com", "nginx-web-ui", 200}} {
		req := httptest.NewRequest("POST", "http://example.com/api/auth/init", strings.NewReader(`{"username":"admin","password":"password123"}`))
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-Requested-With", tc.header)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		expect(t, w, tc.want)
	}
	for i := 0; i < 20; i++ {
		w := request(t, r, "POST", "/api/auth/login", map[string]string{"username": "none", "password": "wrong"}, nil)
		if i == 19 {
			expect(t, w, 429)
		}
	}
}
func TestNoSensitiveDataInAudit(t *testing.T) {
	a, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "secret-password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	w := request(t, r, "POST", "/api/auth/login", credentials, nil)
	expect(t, w, 200)
	cookie := w.Result().Cookies()[0]
	expect(t, request(t, r, "GET", "/api/users", nil, cookie), 200)
	b, e := os.ReadFile(filepath.Join(a.Config.Storage.DBDir, "audit_logs.json"))
	if e != nil {
		t.Fatal(e)
	}
	for _, secret := range []string{"secret-password123", "password_hash", cookie.Value, "nginx_session"} {
		if bytes.Contains(b, []byte(secret)) {
			t.Fatal("审计包含敏感信息")
		}
	}
	expect(t, request(t, r, "PUT", "/api/account/password", map[string]string{"old_password": "secret-password123", "password": "new-password123"}, cookie), 200)
	expect(t, request(t, r, "GET", "/api/users", nil, cookie), 401)
}
