package update

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"nginx_web_ui/internal/version"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestVersionsAndChecksum(t *testing.T) {
	for _, row := range []struct {
		next, current string
		want          bool
	}{
		{"v1.0.0", "dev", true}, {"v1.10.0", "v1.9.9", true}, {"v2.0.0", "v10.0.0", false}, {"v1.0.0", "v1.0.0", false}, {"v1.0.0-rc1", "v0.1.5", false}, {"../bad", "dev", false}, {"v01.0.0", "dev", false},
	} {
		if newer(row.next, row.current) != row.want {
			t.Fatal(row)
		}
	}
	sum := strings.Repeat("a", 64)
	for _, data := range []string{"bad  file", sum + "  other", sum + "  file\n" + sum + "  file"} {
		if _, err := checksum([]byte(data), "file"); err == nil {
			t.Fatal("接受无效校验信息")
		}
	}
	if got, err := checksum([]byte(sum+" *file"), "file"); err != nil || got != sum {
		t.Fatal(got, err)
	}
}
func TestInstall(t *testing.T) {
	oldClient, oldVersion := client, version.Version
	defer func() { client = oldClient; version.Version = oldVersion }()
	version.Version = "v0.9.0"
	for _, mode := range []string{"valid", "checksum", "wrong-version", "bad-config", "missing-asset", "changed-tag", "http-error"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			executable := filepath.Join(dir, "nginx_web_ui")
			if err := os.WriteFile(executable, []byte("old binary"), 0755); err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\nif [ \"$1\" = \"-version\" ]; then echo v1.0.0; exit 0; fi\nexit 0\n"
			if mode == "wrong-version" {
				script = strings.Replace(script, "echo v1.0.0", "echo v9.9.9", 1)
			}
			if mode == "bad-config" {
				script = strings.TrimSuffix(script, "exit 0\n") + "exit 1\n"
			}
			hash := fmt.Sprintf("%x", sha256.Sum256([]byte(script)))
			if mode == "checksum" {
				hash = strings.Repeat("0", 64)
			}
			asset := "nginx_web_ui-linux-" + runtime.GOARCH
			client = &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Scheme != "https" {
					t.Fatal("非 HTTPS")
				}
				var body string
				switch req.URL.Path {
				case "/repos/" + version.Repository + "/releases/latest":
					name := asset
					if mode == "missing-asset" {
						name = "other"
					}
					body = fmt.Sprintf(`{"tag_name":"v1.0.0","assets":[{"name":%q},{"name":"SHA256SUMS"}]}`, name)
				case "/" + version.Repository + "/releases/download/v1.0.0/SHA256SUMS":
					body = hash + "  " + asset
				case "/" + version.Repository + "/releases/download/v1.0.0/" + asset:
					body = script
				default:
					t.Fatal("意外下载地址", req.URL)
				}
				status := 200
				if mode == "http-error" {
					status = 404
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			tag := "v1.0.0"
			if mode == "changed-tag" {
				tag = "v0.9.9"
			}
			err := install(context.Background(), tag, "config.json", executable)
			data, _ := os.ReadFile(executable)
			if mode == "valid" {
				if err != nil || string(data) != script {
					t.Fatal(err, string(data))
				}
			} else if err == nil || string(data) != "old binary" {
				t.Fatal("失败更新覆盖了旧程序", err)
			}
			files, _ := os.ReadDir(dir)
			if len(files) != 1 {
				t.Fatal("临时文件未清理")
			}
		})
	}
}
