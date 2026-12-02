package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"nginx_web_ui/internal/site"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestChangeOneRedirectRule(t *testing.T) {
	a, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	login := request(t, r, "POST", "/api/auth/login", credentials, nil)
	cookie := login.Result().Cookies()[0]
	a.Config.Cloudflare.APIToken = "test-token"
	a.Config.PublicIP = "203.0.113.10"
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	http.DefaultTransport = cloudflareTransport(func(req *http.Request) (*http.Response, error) {
		t.Errorf("单独操作路径时请求了 Cloudflare：%s", req.URL.Path)
		return nil, errors.New("意外的远端请求")
	})
	for _, tc := range []struct{ domain, fallback, lastReturn string }{
		{"paths.example.com", "", "return 404;"},
		{"default.example.com", "https://fallback.example/", `return 302 "https://fallback.example/";`},
	} {
		t.Run(tc.domain, func(t *testing.T) {
			first := site.RedirectRule{Path: "/10009", Target: "https://one.example/"}
			second := site.RedirectRule{Path: "/10010", Target: "https://two.example/"}
			s, err := a.Nginx.Save(context.Background(), "", site.Input{
				Name: "测试站点", Type: "redirect", PrimaryDomain: tc.domain, Domains: []string{"www." + tc.domain},
				SSL: true, Enabled: true, CloudflareSyncKey: "pending", RedirectURL: tc.fallback,
				RedirectRules: []site.RedirectRule{first, second},
			})
			if err != nil {
				t.Fatal(err)
			}
			second.SortOrder, first.SortOrder = s.RedirectRules[0].SortOrder, s.RedirectRules[1].SortOrder
			if second.SortOrder <= first.SortOrder || first.SortOrder == 0 {
				t.Fatal("后添加的路径应排在前面", s.RedirectRules)
			}
			endpoint := func(path string) string { return "/api/sites/" + s.ID + "/redirect-rule?path=" + url.QueryEscape(path) }
			checkRules := func(want ...site.RedirectRule) {
				t.Helper()
				v, err := a.Sites.Get(s.ID)
				if err != nil || !slices.Equal(v.RedirectRules, want) || v.RedirectURL != tc.fallback ||
					v.CloudflareSyncKey != s.CloudflareSyncKey || v.SSL != s.SSL || v.Name != s.Name ||
					v.Enabled != s.Enabled || !slices.Equal(v.Domains, s.Domains) {
					t.Fatalf("路径或域名级配置不符合预期：%+v，%v", v, err)
				}
			}
			expect(t, request(t, r, "DELETE", endpoint(first.Path), nil, nil), 401)
			expect(t, request(t, r, "PUT", endpoint(first.Path), second, cookie), 400)
			checkRules(second, first)

			updated := site.RedirectRule{Path: "/活动/10009", Target: "https://updated.example/"}
			expect(t, request(t, r, "PUT", endpoint(first.Path), updated, cookie), 200)
			updated.SortOrder = first.SortOrder
			checkRules(second, updated)
			expect(t, request(t, r, "DELETE", endpoint(first.Path), nil, cookie), 404)
			expect(t, request(t, r, "DELETE", endpoint(updated.Path), nil, cookie), 200)
			checkRules(second)
			if tc.fallback == "" {
				expect(t, request(t, r, "DELETE", endpoint(second.Path), nil, cookie), 409)
				last, err := a.Sites.Get(s.ID)
				if err != nil {
					t.Fatal(err)
				}
				// 取消勾选 DNS 后，仅删除本地配置。
				expect(t, request(t, r, "DELETE", endpoint(second.Path)+"&confirm_version="+url.QueryEscape(last.UpdatedAt.Format(time.RFC3339Nano))+"&delete_dns=false", nil, cookie), 200)
				if _, err := a.Sites.Get(s.ID); !errors.Is(err, site.ErrNotFound) {
					t.Fatal("站点记录仍存在", err)
				}
				if _, err := os.Stat(filepath.Join(a.Config.Nginx.ConfigDir, tc.domain+".conf")); !os.IsNotExist(err) {
					t.Fatal("配置仍存在", err)
				}
				return
			}
			expect(t, request(t, r, "DELETE", endpoint(second.Path), nil, cookie), 200)
			checkRules()
			config, err := os.ReadFile(filepath.Join(a.Config.Nginx.ConfigDir, tc.domain+".conf"))
			if err != nil || !strings.Contains(string(config), tc.lastReturn) || strings.Contains(string(config), "location =") {
				t.Fatalf("删除最后一条路径后配置有误：%s %v", config, err)
			}
		})
	}
}

func TestLegacyDefaultAndNamedRows(t *testing.T) {
	a, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	login := request(t, r, "POST", "/api/auth/login", credentials, nil)
	cookie := login.Result().Cookies()[0]
	legacy := site.Input{
		Name: "旧名称", Type: "redirect", PrimaryDomain: "example.com", Enabled: true,
		RedirectURL: "https://default.example/",
		RedirectRules: []site.RedirectRule{
			{Path: "/10009", Target: "https://one.example/"},
			{Path: "/10010", Target: "https://two.example/"},
		},
	}
	s, err := a.Nginx.Save(context.Background(), "", legacy)
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/sites/" + s.ID
	defaultURL := base + "/default-redirect"
	route := base + "/redirect-rule?path=/10010"
	named := site.RedirectRule{Name: "10010_PWA", Path: "/10010", Target: "https://updated.example/", PreserveQuery: true}
	expect(t, request(t, r, "PUT", route, named, cookie), 200)
	named.SortOrder = s.RedirectRules[0].SortOrder
	// 不识别名称字段的客户端也能继续保存目标，不能抹掉名称。
	expect(t, request(t, r, "PUT", route, map[string]string{"path": named.Path, "target": named.Target}, cookie), 200)
	expect(t, request(t, r, "PUT", defaultURL, map[string]any{"name": "默认站点", "target": "https://fallback.example/", "preserve_query": true}, cookie), 200)
	expect(t, request(t, r, "PUT", defaultURL, map[string]string{"name": "默认站点", "target": "https://fallback.example/"}, cookie), 200)
	check := func(fallback string, preserve bool) {
		t.Helper()
		v, err := a.Sites.Get(s.ID)
		wantFirst := site.RedirectRule{Name: "旧名称", Path: "/10009", Target: "https://one.example/", SortOrder: s.RedirectRules[1].SortOrder}
		if err != nil || v.RedirectURL != fallback || v.PreserveQuery != preserve || !slices.Equal(v.RedirectRules, []site.RedirectRule{named, wantFirst}) {
			t.Fatal("独立行的名称或跳转有误", v, err)
		}
	}
	check("https://fallback.example/", true)
	// 旧版域名设置提交完整路径列表时也会省略参数选项。
	expect(t, request(t, r, "PUT", base, map[string]any{
		"name": "默认站点", "primary_domain": s.PrimaryDomain, "type": "redirect", "redirect_url": "https://fallback.example/",
		"redirect_rules": []map[string]string{{"path": "/10009", "target": "https://one.example/"}, {"path": named.Path, "target": named.Target}},
	}, cookie), 200)
	check("https://fallback.example/", true)
	named.PreserveQuery = false
	expect(t, request(t, r, "PUT", route, named, cookie), 200)
	expect(t, request(t, r, "DELETE", defaultURL, nil, cookie), 200)
	check("", false)
	config, err := os.ReadFile(filepath.Join(a.Config.Nginx.ConfigDir, s.PrimaryDomain+".conf"))
	if err != nil || !strings.Contains(string(config), "return 404;") || strings.Count(string(config), "return 302") != 2 {
		t.Fatal("清理默认跳转后的 Nginx 配置有误", string(config), err)
	}
	expect(t, request(t, r, "DELETE", defaultURL, nil, cookie), 404)
	manual := site.Input{Name: "手动创建", PrimaryDomain: s.PrimaryDomain, Type: "redirect", RedirectURL: "https://manual.example/", PreserveQuery: true}
	expect(t, request(t, r, "POST", "/api/sites", manual, cookie), 200)
	expect(t, request(t, r, "POST", "/api/sites", manual, cookie), 409)
	check(manual.RedirectURL, true)
	expect(t, request(t, r, "DELETE", base+"?confirm_version="+url.QueryEscape(s.UpdatedAt.Format(time.RFC3339Nano)), nil, cookie), 409)
	check(manual.RedirectURL, true)
}

func TestFinalPathDNSCleanup(t *testing.T) {
	a, r := testApp(t)
	credentials := map[string]string{"username": "admin", "password": "password123"}
	expect(t, request(t, r, "POST", "/api/auth/init", credentials, nil), 200)
	login := request(t, r, "POST", "/api/auth/login", credentials, nil)
	cookie := login.Result().Cookies()[0]
	a.Config.Cloudflare.APIToken = "test-token"
	a.Config.PublicIP = "203.0.113.10"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	offline := false
	requests, deletes := 0, 0
	http.DefaultTransport = cloudflareTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if offline {
			return nil, errors.New("模拟远端不可用")
		}
		var result string
		switch req.Method + " " + req.URL.Path {
		case "GET /client/v4/zones":
			result = `[{"id":"zone","name":"example.com"}]`
		case "GET /client/v4/zones/zone/dns_records":
			result = `[{"id":"record","type":"A","content":"203.0.113.10"}]`
		case "DELETE /client/v4/zones/zone/dns_records/record":
			result = "{}"
			deletes++
		default:
			t.Fatalf("意外的请求 %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":` + result + `}`))}, nil
	})
	in := site.Input{Name: "路径站点", PrimaryDomain: "example.com", Type: "redirect", Enabled: true,
		RedirectRules: []site.RedirectRule{{Path: "/10010", Target: "https://target.example/"}}}
	create := func() site.Site {
		s, err := a.Nginx.Save(context.Background(), "", in)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	removeURL := func(s site.Site) string {
		return "/api/sites/" + s.ID + "/redirect-rule?path=/10010&delete_dns=true&confirm_version=" + url.QueryEscape(s.UpdatedAt.Format(time.RFC3339Nano))
	}
	remove := func(s site.Site, status string) {
		t.Helper()
		res := request(t, r, "DELETE", removeURL(s), nil, cookie)
		expect(t, res, 200)
		if !strings.Contains(res.Body.String(), `"dns_status":"`+status+`"`) {
			t.Fatal(res.Body.String())
		}
		if _, err := a.Sites.Get(s.ID); !errors.Is(err, site.ErrNotFound) {
			t.Fatal("本地站点未删除", err)
		}
		if _, err := os.Stat(filepath.Join(a.Config.Nginx.ConfigDir, "example.com.conf")); !os.IsNotExist(err) {
			t.Fatal("本地配置未删除", err)
		}
	}
	countPending := func(want int) {
		pending, err := a.Sites.DNSCleanups()
		if err != nil || len(pending) != want {
			t.Fatal("待清理数量错误", pending, err)
		}
	}
	s := create()
	// 用非普通配置文件触发本地删除失败，验证 DNS 清理尚未开始。
	blocker := filepath.Join(a.Config.Nginx.ConfigDir, "example.com.conf.disabled")
	if err := os.Mkdir(blocker, 0700); err != nil {
		t.Fatal(err)
	}
	expect(t, request(t, r, "DELETE", removeURL(s), nil, cookie), 400)
	if _, err := a.Sites.Get(s.ID); err != nil || requests != 0 {
		t.Fatal("本地失败不应删除站点或调用 DNS", err, requests)
	}
	countPending(0)
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	remove(s, "deleted")
	countPending(0)
	offline = true
	s = create()
	remove(s, "pending")
	countPending(1)
	reopened, err := Open(a.Config)
	if err != nil {
		t.Fatal(err)
	}
	if pending, err := reopened.Sites.DNSCleanups(); err != nil || len(pending) != 1 || pending[0].ID != s.ID {
		t.Fatal("重启后应能找到原清理任务", pending, err)
	}
	if rows, err := a.Sites.List(); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	w := request(t, r, "GET", "/api/sites/dns-cleanups", nil, cookie)
	expect(t, w, 200)
	if !strings.Contains(w.Body.String(), s.ID) {
		t.Fatal(w.Body.String())
	}
	offline = false
	retry := "/api/sites/dns-cleanups/" + s.ID
	expect(t, request(t, r, "DELETE", retry, nil, cookie), 200)
	countPending(0)
	expect(t, request(t, r, "DELETE", retry, nil, cookie), 200)
	if deletes != 2 {
		t.Fatal("DNS 删除次数错误", deletes)
	}
	offline = true
	s = create()
	remove(s, "pending")
	newSite := create()
	before := requests
	expect(t, request(t, r, "DELETE", "/api/sites/dns-cleanups/"+s.ID, nil, cookie), 200)
	if requests != before {
		t.Fatal("旧任务访问了重建站点的解析")
	}
	if _, err := a.Sites.Get(newSite.ID); err != nil {
		t.Fatal(err)
	}
	countPending(0)
	// 站点设置里清空路径也需要确认；旧页面不能顺带删掉后来添加的路径。
	empty := newSite.Input()
	empty.RedirectRules = []site.RedirectRule{}
	settings := "/api/sites/" + newSite.ID
	expect(t, request(t, r, "PUT", settings, empty, cookie), 409)
	modified := newSite.Input()
	modified.RedirectRules = append(modified.RedirectRules, site.RedirectRule{Path: "/new", Target: "https://target.example/new"})
	modifiedSite, err := a.Nginx.Save(context.Background(), newSite.ID, modified)
	if err != nil {
		t.Fatal(err)
	}
	confirm := func(s site.Site) string {
		return settings + "?delete_dns=false&confirm_version=" + url.QueryEscape(s.UpdatedAt.Format(time.RFC3339Nano))
	}
	expect(t, request(t, r, "PUT", confirm(newSite), empty, cookie), 409)
	expect(t, request(t, r, "PUT", confirm(modifiedSite), empty, cookie), 200)
	if _, err := a.Sites.Get(newSite.ID); !errors.Is(err, site.ErrNotFound) || requests != before {
		t.Fatal("清空路径并保留 DNS 的结果错误", err, requests)
	}
}
