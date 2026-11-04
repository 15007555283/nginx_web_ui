package api

import (
	"encoding/json"
	"nginx_web_ui/internal/site"
	"os"
	"path/filepath"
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

func TestCloudflareDeleteFailurePreservesSite(t *testing.T) {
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
	a.Config.Cloudflare.APIToken = "test-token"
	expect(t, request(t, r, "DELETE", "/api/sites/"+result.Data.ID, nil, cookie), 502)
	if _, err := a.Sites.Get(result.Data.ID); err != nil {
		t.Fatal("远端失败后站点丢失", err)
	}
	if _, err := os.Stat(filepath.Join(a.Config.Nginx.ConfigDir, "example.com.conf")); err != nil {
		t.Fatal("远端失败后配置丢失", err)
	}
	a.Config.Cloudflare.APIToken = ""
	expect(t, request(t, r, "DELETE", "/api/sites/"+result.Data.ID, nil, cookie), 200)
}
