package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"nginx_web_ui/internal/site"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloudflareSaveFailureCanRetry(t *testing.T) {
	a, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	login := request(t, r, "POST", "/api/auth/login", credentials, nil)
	cookie := login.Result().Cookies()[0]
	in := site.Input{Name: "测试", PrimaryDomain: "example.com", Type: "static", SSL: true}
	expect(t, request(t, r, "POST", "/api/sites", in, cookie), 400)
	rows, _ := a.Sites.List()
	if len(rows) != 0 {
		t.Fatal("缺少配置不应保存SSL站点")
	}
	// 使用无效源站IP模拟同步失败，不发出真实网络请求。
	a.Config.Cloudflare.APIToken = "test-token"
	w := request(t, r, "POST", "/api/sites", map[string]string{
		"name": in.Name, "primary_domain": in.PrimaryDomain, "type": in.Type,
	}, cookie)
	expect(t, w, 502)
	var result struct {
		Data site.Site `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Data.ID == "" || !result.Data.Enabled || !result.Data.SSL {
		t.Fatal(result.Data)
	}
	rows, _ = a.Sites.List()
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	a.Config.Cloudflare.APIToken = ""
	in.SSL = false
	expect(t, request(t, r, "PUT", "/api/sites/"+result.Data.ID, in, cookie), 200)
	rows, _ = a.Sites.List()
	if len(rows) != 1 || rows[0].SSL {
		t.Fatal(rows)
	}
}

type cloudflareTransport func(*http.Request) (*http.Response, error)

func (f cloudflareTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSiteAndCloudflareDeletesAreIndependent(t *testing.T) {
	a, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	login := request(t, r, "POST", "/api/auth/login", credentials, nil)
	cookie := login.Result().Cookies()[0]
	in := site.Input{Name: "测试删除", PrimaryDomain: "example.com", Type: "static"}
	w := request(t, r, "POST", "/api/sites", in, cookie)
	expect(t, w, 200)
	var result struct {
		Data site.Site `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	sitePath := "/api/sites/" + result.Data.ID
	dnsPath := sitePath + "/cloudflare-dns"
	configPath := filepath.Join(a.Config.Nginx.ConfigDir, "example.com.conf")
	expect(t, request(t, r, "DELETE", dnsPath, nil, nil), 401)
	expect(t, request(t, r, "DELETE", dnsPath, nil, cookie), 400)

	// 拦截所有远端请求，验证两个入口各自的副作用。
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	requests, deletes := 0, 0
	available := false
	http.DefaultTransport = cloudflareTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if !available {
			return nil, errors.New("模拟 Cloudflare 不可用")
		}
		var result string
		switch req.Method + " " + req.URL.Path {
		case "GET /client/v4/zones":
			result = `[{"id":"zone","name":"example.com"}]`
		case "GET /client/v4/zones/zone/dns_records":
			result = `[{"id":"record","type":"A","content":"203.0.113.10"}]`
		case "DELETE /client/v4/zones/zone/dns_records/record":
			deletes++
			result = `{"id":"record"}`
		default:
			t.Fatalf("意外的 Cloudflare 请求 %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":` + result + `}`))}, nil
	})
	a.Config.Cloudflare.APIToken = "test-token"
	a.Config.PublicIP = "203.0.113.10"
	expect(t, request(t, r, "DELETE", dnsPath, nil, cookie), 502)
	available = true
	expect(t, request(t, r, "DELETE", dnsPath, nil, cookie), 200)
	if deletes != 1 {
		t.Fatalf("应仅删除一条解析，实际 %d", deletes)
	}
	if _, err := a.Sites.Get(result.Data.ID); err != nil {
		t.Fatal("删除解析后站点丢失", err)
	}
	if _, err := os.Stat(configPath); err != nil {
		t.Fatal("删除解析后配置丢失", err)
	}

	available = false
	before := requests
	expect(t, request(t, r, "DELETE", sitePath, nil, cookie), 200)
	if requests != before {
		t.Fatal("删除本地站点时请求了 Cloudflare")
	}
	if _, err := a.Sites.Get(result.Data.ID); !errors.Is(err, site.ErrNotFound) {
		t.Fatal("站点记录未删除", err)
	}
	if _, err := os.Stat(configPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("站点配置未删除", err)
	}
}
