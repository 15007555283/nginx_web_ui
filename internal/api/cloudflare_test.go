package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"nginx_web_ui/internal/site"
	"os"
	"path/filepath"
	"slices"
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

func TestPathRulesReuseCloudflareSync(t *testing.T) {
	a, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	login := request(t, r, "POST", "/api/auth/login", credentials, nil)
	cookie := login.Result().Cookies()[0]
	a.Config.Cloudflare.APIToken = "test-token"
	a.Config.PublicIP = "203.0.113.10"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	requests, dnsWrites := 0, 0
	failSSL := false
	http.DefaultTransport = cloudflareTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		result := "{}"
		switch req.Method + " " + req.URL.Path {
		case "GET /client/v4/zones":
			result = `[{"id":"zone","name":"example.com"}]`
		case "GET /client/v4/zones/zone/dns_records":
			if req.URL.Query().Get("name") != "example.com" {
				t.Fatal("DNS 查询包含路径")
			}
			result = "[]"
		case "POST /client/v4/zones/zone/dns_records":
			dnsWrites++
		case "PATCH /client/v4/zones/zone/settings/ssl":
			if failSSL {
				return nil, errors.New("模拟 SSL 同步失败")
			}
		default:
			t.Fatalf("意外的请求 %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":` + result + `}`))}, nil
	})
	in := site.Input{Name: "路径跳转", PrimaryDomain: "example.com", Type: "redirect", RedirectRules: []site.RedirectRule{
		{Path: "/10009", Target: "https://one.example/"},
	}}
	expect(t, request(t, r, "POST", "/api/sites", in, cookie), 200)
	before := requests
	second := site.Input{Name: "第二次填写的名称", PrimaryDomain: "Example.com", Type: "redirect", SSL: true,
		RedirectRules: []site.RedirectRule{{Path: "/10010", Target: "https://two.example/"}}}
	expect(t, request(t, r, "POST", "/api/sites", second, cookie), 200)
	in.RedirectRules = append(in.RedirectRules, second.RedirectRules[0])
	second.RedirectRules[0].Target = "https://duplicate.example/"
	expect(t, request(t, r, "POST", "/api/sites", second, cookie), 400)
	rows, err := a.Sites.List()
	if err != nil || len(rows) != 1 || len(rows[0].RedirectRules) != 2 || dnsWrites != 1 {
		t.Fatalf("两个路径应共用一个站点和一次 DNS 写入：%+v, %d, %v", rows, dnsWrites, err)
	}
	namedRules := slices.Clone(in.RedirectRules)
	namedRules[0].Name, namedRules[1].Name = in.Name, second.Name
	slices.Reverse(namedRules)
	for i := range namedRules {
		namedRules[i].SortOrder = rows[0].RedirectRules[i].SortOrder
	}
	if namedRules[0].SortOrder <= namedRules[1].SortOrder || namedRules[1].SortOrder == 0 {
		t.Fatal("先后提交的路径应按创建顺序倒序保存", rows[0].RedirectRules)
	}
	if rows[0].Name != in.Name || rows[0].SSL || rows[0].RedirectURL != "" || !slices.Equal(rows[0].RedirectRules, namedRules) || requests != before {
		t.Fatal("追加或重复添加路径修改了原配置或调用了 Cloudflare", rows[0], requests)
	}
	path := "/api/sites/" + rows[0].ID
	in.RedirectRules[0].Target = "https://updated.example/"
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	in.RedirectRules = in.RedirectRules[1:]
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	if requests != before {
		t.Fatal("修改路径或重复保存时请求了 Cloudflare")
	}
	// 旧格式记录和客户端都能继续编辑，显式空数组才会清空路径。
	if err := a.Sites.SetCloudflareSyncKey(rows[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	in.RedirectURL = "https://fallback.example/"
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	in.RedirectRules = nil
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	saved, err := a.Sites.Get(rows[0].ID)
	if err != nil || len(saved.RedirectRules) != 1 || saved.RedirectRules[0].Name != second.Name {
		t.Fatal(saved, err)
	}
	in.RedirectRules = []site.RedirectRule{}
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	saved, err = a.Sites.Get(rows[0].ID)
	if err != nil || len(saved.RedirectRules) != 0 || requests != before {
		t.Fatal(saved, err, requests)
	}
	in.SSL, failSSL = true, true
	expect(t, request(t, r, "PUT", path, in, cookie), 502)
	failSSL = false
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	if dnsWrites != 3 {
		t.Fatal("SSL 设置变更或失败重试未同步", dnsWrites)
	}
	a.Config.PublicIP = "203.0.113.20"
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	if dnsWrites != 4 {
		t.Fatal("源站 IP 变更后未同步", dnsWrites)
	}
	expect(t, request(t, r, "DELETE", path+"/cloudflare-dns", nil, cookie), 200)
	before = requests
	in.RedirectRules = []site.RedirectRule{{Path: "/new", Target: "https://new.example/"}}
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	if requests != before {
		t.Fatal("仅编辑路径时恢复了已移除的解析")
	}
	expect(t, request(t, r, "PUT", path, in, cookie), 200)
	if dnsWrites != 5 {
		t.Fatal("移除解析后原样保存应重新同步")
	}
}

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
