package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	b, e := os.ReadFile("../../config.example.json")
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(t.TempDir(), "config.json")
	if e = os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	c, e := Load(p)
	if e != nil || !filepath.IsAbs(c.Storage.DBDir) {
		t.Fatal(c, e)
	}
	for _, s := range []string{`{`, string(b) + ` {}`, strings.Replace(string(b), `"enabled": false`, `"enabled": true`, 1), strings.Replace(string(b), `8080`, `0`, 1), strings.Replace(string(b), `"host"`, `"unknown"`, 1)} {
		if e = os.WriteFile(p, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = Load(p); e == nil {
			t.Fatal("应拒绝无效配置")
		}
	}
}

func TestDirectoryPermissionsAndOverlap(t *testing.T) {
	b, e := os.ReadFile("../../config.example.json")
	if e != nil {
		t.Fatal(e)
	}
	root := t.TempDir()
	p := filepath.Join(root, "config.json")
	s := strings.ReplaceAll(string(b), "/etc/nginx/conf.d/nginx_web_ui", filepath.Join(root, "conf"))
	s = strings.ReplaceAll(s, "/data/wwwroot", filepath.Join(root, "www"))
	if e = os.WriteFile(p, []byte(s), 0600); e != nil {
		t.Fatal(e)
	}
	c, e := Load(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = c.InitDirs(); e != nil {
		t.Fatal(e)
	}
	info, e := os.Stat(c.Storage.WWWRoot)
	if e != nil || info.Mode().Perm()&0005 != 0005 {
		t.Fatal("Nginx 无法遍历站点根目录", e)
	}
	s = strings.Replace(s, `"./db"`, `"./data/tmp"`, 1)
	os.WriteFile(p, []byte(s), 0600)
	if _, e = Load(p); e == nil {
		t.Fatal("允许存储目录重叠")
	}
}

func TestCloudflareConfig(t *testing.T) {
	b, err := os.ReadFile("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, publicIP, cloudflare string
		wantActive, wantError      bool
	}{
		{"新配置", "203.0.113.10", `{"enabled":true,"api_token":"test","account_id":"account","proxied":true,"ttl":1}`, true, false},
		{"旧配置兼容", "", `{"api_token":"test","origin_ip":"203.0.113.10"}`, true, false},
		{"明确禁用", "", `{"enabled":false,"api_token":"test"}`, false, false},
		{"空Token", "203.0.113.10", `{"enabled":true}`, false, true},
		{"无效IP", "bad", `{"enabled":true,"api_token":"test"}`, false, true},
		{"无效TTL", "203.0.113.10", `{"enabled":true,"api_token":"test","ttl":2}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(b, &raw); err != nil {
				t.Fatal(err)
			}
			raw["cloudflare"] = json.RawMessage(tc.cloudflare)
			raw["public_ip"], _ = json.Marshal(tc.publicIP)
			data, _ := json.Marshal(raw)
			p := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(p, data, 0600); err != nil {
				t.Fatal(err)
			}
			c, err := Load(p)
			if (err != nil) != tc.wantError {
				t.Fatalf("错误状态不匹配: %v", err)
			}
			if err == nil && c.Cloudflare.Active() != tc.wantActive {
				t.Fatal("启用状态错误")
			}
			if tc.wantActive && (c.PublicIP != "203.0.113.10" || !c.Cloudflare.Proxied || c.Cloudflare.TTL != 1) {
				t.Fatal("地址或默认值不匹配")
			}
		})
	}
}

func TestLocalModePaths(t *testing.T) {
	b, err := os.ReadFile("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	p := filepath.Join(root, "config.json")
	b = []byte(strings.Replace(string(b), `"local_mode": false`, `"local_mode": true`, 1))
	if err = os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{c.Nginx.ConfigDir, c.Storage.DBDir, c.Storage.WWWRoot, c.Storage.UploadDir, c.Storage.TmpDir, c.Log.File} {
		if !strings.HasPrefix(path, filepath.Join(root, "data", "local")+string(filepath.Separator)) {
			t.Fatal("本地路径未隔离", path)
		}
	}
	if err = c.InitDirs(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(c.Nginx.ConfigDir); err != nil {
		t.Fatal(err)
	}
}
