package api

import (
	"archive/zip"
	"bytes"
	"context"
	"mime/multipart"
	"net/http/httptest"
	"nginx_web_ui/internal/nginx"
	"nginx_web_ui/internal/site"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type failedRunner struct{}

func (failedRunner) Run(_ context.Context, c string) nginx.Result {
	return nginx.Result{Command: c, ExitCode: 1, Stderr: "mock invalid configuration"}
}
func TestUploadAPIAndErrors(t *testing.T) {
	a, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	w := request(t, r, "POST", "/api/auth/login", credentials, nil)
	expect(t, w, 200)
	cookie := w.Result().Cookies()[0]
	v, e := a.Nginx.Save(context.Background(), "", site.Input{Name: "static", PrimaryDomain: "example.com", Type: "static", Enabled: true})
	if e != nil {
		t.Fatal(e)
	}
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	f, e := z.Create("dist/index.html")
	if e != nil {
		t.Fatal(e)
	}
	f.Write([]byte("hello"))
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	part, e := m.CreateFormFile("file", "site.zip")
	if e != nil {
		t.Fatal(e)
	}
	part.Write(archive.Bytes())
	m.Close()
	req := httptest.NewRequest("POST", "/api/sites/"+v.ID+"/upload", &body)
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("X-Requested-With", "nginx-web-ui")
	req.AddCookie(cookie)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	expect(t, w, 200)
	if _, e = os.Stat(filepath.Join(a.Config.Storage.WWWRoot, "example.com", "dist", "index.html")); e != nil {
		t.Fatal(e)
	}
	expect(t, request(t, r, "GET", "/api/sites/missing", nil, cookie), 404)
	expect(t, request(t, r, "POST", "/api/sites", map[string]any{"name": "x", "unexpected": true}, cookie), 400)
	a.Nginx.Runner = failedRunner{}
	w = request(t, r, "PUT", "/api/sites/"+v.ID, site.Input{Name: "static", PrimaryDomain: "example.com", Type: "static"}, cookie)
	expect(t, w, 500)
	if !strings.Contains(w.Body.String(), "NGINX_TEST_FAILED") {
		t.Fatal(w.Body.String())
	}
	w = request(t, r, "POST", "/api/nginx/test", nil, cookie)
	expect(t, w, 500)
	if !strings.Contains(w.Body.String(), `"data":null`) {
		t.Fatal(w.Body.String())
	}
}
