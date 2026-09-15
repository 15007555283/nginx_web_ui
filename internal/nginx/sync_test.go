package nginx

import (
	"nginx_web_ui/internal/site"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
