package api

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"nginx_web_ui/internal/config"
	"nginx_web_ui/internal/nginx"
	"nginx_web_ui/internal/site"
	"path/filepath"
	"slices"
	"testing"
)

type mockRunner struct{}

func (mockRunner) Run(_ context.Context, c string) nginx.Result {
	return nginx.Result{Command: c, ExitCode: 0}
}

func TestConcurrentPathAddsPreserveSiteSettings(t *testing.T) {
	a, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	login := request(t, r, "POST", "/api/auth/login", credentials, nil)
	cookie := login.Result().Cookies()[0]
	original, err := a.Nginx.Save(context.Background(), "", site.Input{
		Name: "已有跳转站点", PrimaryDomain: "example.com", Domains: []string{"www.example.com"},
		Type: "redirect", RedirectURL: "https://default.example/", CloudflareSyncKey: "removed",
	})
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan *httptest.ResponseRecorder, 2)
	for _, path := range []string{"/10009", "/10010"} {
		go func() {
			input := site.Input{PrimaryDomain: original.PrimaryDomain, Type: "redirect",
				RedirectRules: []site.RedirectRule{{Path: path, Target: "https://target.example" + path}}}
			results <- request(t, r, "POST", "/api/sites", input, cookie)
		}()
	}
	for range 2 {
		expect(t, <-results, 200)
	}
	saved, err := a.Sites.Get(original.ID)
	if err != nil || saved.Enabled || saved.Name != original.Name || saved.RedirectURL != original.RedirectURL ||
		!slices.Equal(saved.Domains, original.Domains) || saved.CloudflareSyncKey != "removed" {
		t.Fatal("追加路径覆盖了域名级配置", saved, err)
	}
	if len(saved.RedirectRules) != 2 || saved.RedirectRules[0].Path == saved.RedirectRules[1].Path {
		t.Fatal("并发添加丢失了路径", saved.RedirectRules)
	}
	addPath := site.Input{PrimaryDomain: "static.example.com", Type: "redirect",
		RedirectRules: []site.RedirectRule{{Path: "/10009", Target: "https://target.example/"}}}
	expect(t, request(t, r, "POST", "/api/sites", site.Input{Name: "静态站点", PrimaryDomain: addPath.PrimaryDomain, Type: "static"}, cookie), 200)
	expect(t, request(t, r, "POST", "/api/sites", addPath, cookie), 409)
}
func testApp(t *testing.T) (*App, *gin.Engine) {
	t.Helper()
	c := config.Config{}
	root := t.TempDir()
	c.Storage.DBDir = filepath.Join(root, "db")
	c.Storage.WWWRoot = filepath.Join(root, "www")
	c.Storage.UploadDir = filepath.Join(root, "uploads")
	c.Storage.TmpDir = filepath.Join(root, "tmp")
	c.Nginx.ConfigDir = filepath.Join(root, "conf")
	c.Log.File = filepath.Join(root, "logs/app.log")
	c.Session.ExpireHours = 1
	c.Nginx.TimeoutSeconds = 1
	c.Nginx.AutoReload = true
	c.Nginx.TestCommand = "mock-test"
	c.Nginx.ReloadCommand = "mock-reload"
	c.Nginx.RestartCommand = "mock-restart"
	c.Upload.MaxSizeMB = 1
	c.Upload.MaxFiles = 10
	c.Upload.MaxExpandedMB = 1
	if e := c.InitDirs(); e != nil {
		t.Fatal(e)
	}
	a, e := Open(c)
	if e != nil {
		t.Fatal(e)
	}
	a.Nginx.Runner = mockRunner{}
	r := New()
	a.Routes(r)
	return a, r
}
func request(t *testing.T, r http.Handler, method, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	if body != nil {
		if e := json.NewEncoder(&b).Encode(body); e != nil {
			t.Fatal(e)
		}
	}
	req := httptest.NewRequest(method, path, &b)
	req.Header.Set("X-Requested-With", "nginx-web-ui")
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}
func expect(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("want %d got %d %s", status, w.Code, w.Body.String())
	}
}
func TestFrontendContract(t *testing.T) {
	_, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "GET", "/api/sites", nil, nil), 401)
	expect(t, request(t, r, "GET", "/api/system/version", nil, nil), 401)
	expect(t, request(t, r, "GET", "/api/system/check-update", nil, nil), 401)
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 400)
	w := request(t, r, "POST", "/api/auth/login", credentials, nil)
	expect(t, w, 200)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal(cookies)
	}
	cookie := cookies[0]
	for _, path := range []string{"/api/system/version", "/api/auth/me", "/api/users", "/api/sites", "/api/nginx/status", "/api/audit-logs?page=1&page_size=20"} {
		expect(t, request(t, r, "GET", path, nil, cookie), 200)
	}
	in := map[string]any{"name": "示例", "primary_domain": "example.com", "domains": []string{"www.example.com"}, "type": "redirect", "redirect_url": "https://target.example.com", "enabled": false}
	w = request(t, r, "POST", "/api/sites", in, cookie)
	expect(t, w, 200)
	var result struct {
		Data site.Site `json:"data"`
	}
	if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
		t.Fatal(e)
	}
	if !result.Data.Enabled || len(result.Data.Domains) != 1 || result.Data.Domains[0] != "example.com" {
		t.Fatal(result.Data)
	}
	id := result.Data.ID
	for _, action := range []string{"disable", "enable"} {
		expect(t, request(t, r, "POST", "/api/sites/"+id+"/"+action, nil, cookie), 404)
	}
	expect(t, request(t, r, "DELETE", "/api/sites/"+id, nil, cookie), 200)
	for _, action := range []string{"test", "reload", "restart"} {
		expect(t, request(t, r, "POST", "/api/nginx/"+action, nil, cookie), 200)
	}
	expect(t, request(t, r, "POST", "/api/auth/logout", nil, cookie), 200)
	expect(t, request(t, r, "GET", "/api/auth/me", nil, cookie), 401)
}
