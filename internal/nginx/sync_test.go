package nginx

import (
	"nginx_web_ui/internal/site"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPathRedirectConfigRoundTrip(t *testing.T) {
	in := input()
	in.RedirectRules = []site.RedirectRule{
		{Path: "/10009", Target: "https://one.example/page?x=1&y=2"},
		{Path: "/10010", Target: "https://two.example/"},
	}
	for _, fallback := range []string{"", "https://fallback.example/"} {
		in.RedirectURL = fallback
		s, err := site.Prepare(nil, "", in)
		if err != nil {
			t.Fatal(err)
		}
		data, err := Generate(s, "/www")
		if err != nil {
			t.Fatal(err)
		}
		config := string(data)
		for _, rule := range in.RedirectRules {
			want := "location = " + quote(rule.Path) + " {\n        return 302 " + quote(rule.Target) + ";"
			if !strings.Contains(config, want) {
				t.Fatal(config)
			}
		}
		parsed, err := parseSite(data, "example.com.conf", "/www")
		if err != nil || parsed.RedirectURL != fallback || !slices.EqualFunc(parsed.RedirectRules, s.RedirectRules, func(a, b site.RedirectRule) bool {
			return a.Path == b.Path && a.Target == b.Target
		}) {
			t.Fatalf("路径配置导入不一致：%+v %v", parsed, err)
		}
		unsupported := strings.Replace(config, "location =", "location ^~", 1)
		if _, err := parseSite([]byte(unsupported), "example.com.conf", "/www"); err == nil {
			t.Fatal("导入时忽略了不支持的匹配方式")
		}
	}
}

func TestEmptyRedirectConfigRoundTrip(t *testing.T) {
	s := site.Site{Name: "保留的站点", Type: "redirect", PrimaryDomain: "example.com"}
	data, err := Generate(s, "/www")
	if err != nil || !strings.Contains(string(data), "return 404;") {
		t.Fatalf("空站点配置错误：%s %v", data, err)
	}
	in, err := parseSite(data, "example.com.conf", "/www")
	if err != nil || in.Type != "redirect" || in.PrimaryDomain != s.PrimaryDomain || in.RedirectURL != "" || len(in.RedirectRules) > 0 {
		t.Fatalf("导入空站点配置失败：%+v %v", in, err)
	}
}

func TestLongRedirectRoundTrip(t *testing.T) {
	const prefix = "https://target.example/?fixed="
	// 让 $args 和多字节字符分别跨过分段边界。
	base := prefix + strings.Repeat("a", 3996-len(prefix))
	target := base + "#" + strings.Repeat("推广", 2000)
	s := site.Site{Name: "长链接", PrimaryDomain: "example.com", Type: "redirect",
		RedirectURL: target, PreserveQuery: true}
	for _, rules := range [][]site.RedirectRule{nil, {
		{Path: "/fixed", Target: target}, {Path: "/query", Target: target, PreserveQuery: true},
	}} {
		s.RedirectRules = rules
		data, err := Generate(s, "/www")
		if err != nil {
			t.Fatal(err)
		}
		config := string(data)
		if !strings.Contains(config, "set "+redirectPartName(1)) {
			t.Fatal("长目标未分段")
		}
		in, err := parseSite(data, "example.com.conf", "/www")
		if err != nil || in.RedirectURL != target || !in.PreserveQuery || !slices.Equal(in.RedirectRules, rules) {
			t.Fatalf("长目标同步有误：%v", err)
		}
		altered := strings.Replace(config, redirectPartName(0)+redirectPartName(1), redirectPartName(1)+redirectPartName(0), 1)
		if _, err := parseSite([]byte(altered), "example.com.conf", "/www"); err == nil {
			t.Fatal("错误接受了引用乱序的跳转片段")
		}
	}
}

func TestPreserveQueryRedirect(t *testing.T) {
	for _, tc := range []struct{ target, expression string }{
		{"https://kkk.hhh.com", "https://kkk.hhh.com?$args"},
		{"https://target.example/page#part?x", "https://target.example/page?$args#part?x"},
		{"https://target.example/?fixed=%26#part", "https://target.example/?fixed=%26&$args#part"},
		{"https://target.example/?", "https://target.example/?$args"},
		{"https://target.example/?x=1&", "https://target.example/?x=1&$args"},
	} {
		s := site.Site{Name: "参数跳转", PrimaryDomain: "example.com", Type: "redirect", RedirectURL: tc.target, PreserveQuery: true}
		for _, rules := range [][]site.RedirectRule{nil, {
			{Path: "/1002", Target: tc.target, PreserveQuery: true},
			{Path: "/fixed", Target: tc.target},
		}} {
			s.RedirectRules = rules
			data, err := Generate(s, "/www")
			if err != nil {
				t.Fatal(err)
			}
			want := 1
			if len(rules) > 0 {
				want++
			}
			if strings.Count(string(data), `return 302 "`+tc.expression+`";`) != want ||
				strings.Count(string(data), `return 302 "`+tc.target+`";`) != 1+len(rules) {
				t.Fatalf("带参数或无参数的跳转配置有误：%s", data)
			}
			in, err := parseSite(data, "example.com.conf", "/www")
			if err != nil || !in.PreserveQuery || in.RedirectURL != tc.target || !slices.Equal(rules, in.RedirectRules) {
				t.Fatalf("同步参数设置失败：%+v %v", in, err)
			}
			changed := strings.Replace(string(data), tc.expression, "https://other.example/?$args", 1)
			if _, err := parseSite([]byte(changed), "example.com.conf", "/www"); err == nil {
				t.Fatal("同步时忽略了条件分支的目标差异")
			}
		}
	}
}

func TestSync(t *testing.T) {
	m, runner := manager(t)
	redirect := "# existing\nserver { server_name example.com www.example.com; return 302 'https://target.com/a?x=1&y=2'; listen 80; }"
	static, err := Generate(site.Site{Name: "static", PrimaryDomain: "static.com", Type: "static"}, m.Config.Storage.WWWRoot)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"example.com.conf":         redirect,
		"static.com.conf.disabled": string(static),
		"complex.com.conf":         "server { listen 80; server_name complex.com; location / { proxy_pass http://localhost; } }",
		"other.com.conf":           "server { listen 80; server_name other.com www.example.com; return 302 https://target.com; }",
		"double.com.conf":          "server {}", "double.com.conf.disabled": "server {}",
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(m.Config.Nginx.ConfigDir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(m.Config.Nginx.ConfigDir, "example.com.conf"), filepath.Join(m.Config.Nginx.ConfigDir, "link.com.conf")); err != nil {
		t.Fatal(err)
	}
	result, err := m.Sync()
	if err != nil || result.Imported != 2 || len(result.Skipped) != 5 {
		t.Fatalf("%+v %v", result, err)
	}
	rows, err := m.Sites.List()
	if err != nil || len(rows) != 2 || !rows[0].Enabled || rows[1].Enabled {
		t.Fatalf("%+v %v", rows, err)
	}
	again, err := m.Sync()
	after, _ := m.Sites.List()
	if err != nil || again.Imported != 0 || after[0].ID != rows[0].ID || !after[0].UpdatedAt.Equal(rows[0].UpdatedAt) {
		t.Fatal("重复同步修改了已有记录", err)
	}
	if len(runner.calls) != 0 {
		t.Fatal("同步不应调用 Nginx 命令")
	}
	for name, data := range files {
		actual, err := os.ReadFile(filepath.Join(m.Config.Nginx.ConfigDir, name))
		if err != nil || string(actual) != data {
			t.Fatal("同步修改了配置", name, err)
		}
	}
	for _, invalid := range []string{
		strings.Replace(redirect, "302", "301", 1),
		strings.Replace(redirect, "listen 80;", "listen 443 ssl;", 1),
		strings.Replace(redirect, "listen 80;", "listen 80; access_log off;", 1),
		redirect + "server {}",
		strings.Replace(redirect, "listen 80;", "listen 80; listen 80;", 1),
		strings.Replace(redirect, "https://target.com/a?x=1&y=2", "https://target.com/$request_uri", 1),
	} {
		if _, err := parseSite([]byte(invalid), "example.com.conf", m.Config.Storage.WWWRoot); err == nil {
			t.Fatal("错误接受复杂配置", invalid)
		}
	}
	if _, err := parseSite([]byte(redirect), "mismatch.com.conf", m.Config.Storage.WWWRoot); err == nil {
		t.Fatal("接受了错误文件名")
	}
}
