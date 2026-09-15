package cloudflare

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"nginx_web_ui/internal/config"
	"strings"
	"testing"
)

type handlerTransport struct{ handler http.Handler }

func (h handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	h.handler.ServeHTTP(w, r)
	return w.Result(), nil
}

func TestSync(t *testing.T) {
	for _, tc := range []struct {
		name, records, ip string
		ssl               bool
		fail              string
		wantError         string
	}{
		{"创建并开启灵活SSL", `[]`, "203.0.113.10", true, "", ""},
		{"更新已有记录", `[{"id":"record","type":"A"}]`, "203.0.113.10", false, "", ""},
		{"CNAME改为IPv6", `[{"id":"record","type":"CNAME"}]`, "2001:db8::1", true, "", ""},
		{"多条地址拒绝覆盖", `[{"id":"one","type":"A"},{"id":"two","type":"AAAA"}]`, "203.0.113.10", true, "", "多条"},
		{"权限失败", `[]`, "203.0.113.10", true, "zones", "错误码 10000"},
		{"未托管", `[]`, "203.0.113.10", true, "missing", "未找到"},
		{"DNS失败", `[]`, "203.0.113.10", true, "dns", "错误码 10000"},
		{"SSL部分失败", `[]`, "203.0.113.10", true, "ssl", "DNS 已同步"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dnsWrites, sslWrites := 0, 0
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer secret-token" {
					t.Error("缺少 Bearer Token")
				}
				fail := func() {
					w.WriteHeader(403)
					fmt.Fprint(w, `{"success":false,"errors":[{"code":10000,"message":"secret-token"}]}`)
				}
				if r.URL.Path == "/zones" {
					if r.URL.Query().Get("account.id") != "test-account" {
						t.Error("缺少账户过滤")
					}
					if tc.fail == "zones" {
						fail()
						return
					}
					if r.URL.Query().Get("name") == "example.com" && tc.fail != "missing" {
						fmt.Fprint(w, `{"success":true,"result":[{"id":"zone","name":"example.com"}]}`)
					} else {
						fmt.Fprint(w, `{"success":true,"result":[]}`)
					}
					return
				}
				if r.Method == "GET" && r.URL.Path == "/zones/zone/dns_records" {
					if r.URL.Query().Get("name") != "www.example.com" {
						t.Error("解析范围不是主域名")
					}
					fmt.Fprintf(w, `{"success":true,"result":%s}`, tc.records)
					return
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if strings.HasPrefix(r.URL.Path, "/zones/zone/dns_records") {
					dnsWrites++
					method := "POST"
					if tc.records != `[]` {
						method = "PATCH"
					}
					if r.Method != method || body["name"] != "www.example.com" || body["content"] != tc.ip || body["proxied"] != tc.ssl || body["ttl"] != float64(1) {
						t.Errorf("DNS请求错误: %s %v", r.Method, body)
					}
					kind := "A"
					if strings.Contains(tc.ip, ":") {
						kind = "AAAA"
					}
					if body["type"] != kind {
						t.Error(body)
					}
					if tc.fail == "dns" {
						fail()
						return
					}
				} else if r.URL.Path == "/zones/zone/settings/ssl" {
					sslWrites++
					if r.Method != "PATCH" || body["value"] != "flexible" {
						t.Error(body)
					}
					if tc.fail == "ssl" {
						fail()
						return
					}
				} else {
					t.Errorf("未知请求: %s", r.URL.Path)
				}
				fmt.Fprint(w, `{"success":true,"result":{}}`)
			})
			client := New(config.Cloudflare{APIToken: "secret-token", AccountID: "test-account"}, tc.ip)
			client.baseURL = "https://cloudflare.test"
			client.http.Transport = handlerTransport{handler}
			err := client.Sync(context.Background(), "www.example.com", tc.ssl)
			if tc.wantError == "" && err != nil {
				t.Fatal(err)
			}
			if tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("错误不匹配: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "secret-token") {
				t.Fatal("泄露密钥")
			}
			if tc.wantError == "" && dnsWrites != 1 {
				t.Fatal("DNS未写入")
			}
			if tc.wantError == "" && tc.ssl && sslWrites != 1 {
				t.Fatal("未设置SSL")
			}
			if !tc.ssl && sslWrites != 0 {
				t.Fatal("不应修改Zone SSL")
			}
			if (tc.fail == "zones" || tc.fail == "missing" || tc.name == "多条地址拒绝覆盖") && dnsWrites != 0 {
				t.Fatal("错误时不应写DNS")
			}
		})
	}
}

func TestProxyConfig(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		enabled, proxied, ssl bool
		ttl, wantTTL          int
		wantProxy             bool
	}{
		{"默认代理且未启用SSL", true, true, false, 300, 1, true},
		{"仅DNS使用自定义TTL", true, false, false, 300, 300, false},
		{"开启SSL强制代理", true, false, true, 300, 1, true},
		{"禁用后不请求", false, true, true, 1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			c := New(config.Cloudflare{Enabled: &tc.enabled, APIToken: "test-token", Proxied: tc.proxied, TTL: tc.ttl}, "203.0.113.10")
			c.http.Transport = handlerTransport{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !tc.enabled {
					t.Fatal("禁用后不应请求 Cloudflare")
				}
				switch {
				case strings.HasSuffix(r.URL.Path, "/zones"):
					fmt.Fprint(w, `{"success":true,"result":[{"id":"zone","name":"example.com"}]}`)
				case r.Method == "GET":
					fmt.Fprint(w, `{"success":true,"result":[]}`)
				case r.Method == "POST":
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if body["proxied"] != tc.wantProxy || body["ttl"] != float64(tc.wantTTL) {
						t.Fatal(body)
					}
					writes++
					fmt.Fprint(w, `{"success":true,"result":{}}`)
				default:
					if !tc.ssl {
						t.Fatal("未开启SSL时不应修改Zone SSL")
					}
					fmt.Fprint(w, `{"success":true,"result":{}}`)
				}
			})}
			if err := c.Sync(context.Background(), "example.com", tc.ssl); err != nil {
				t.Fatal(err)
			}
			if tc.enabled && writes != 1 {
				t.Fatal("未写入DNS")
			}
		})
	}
}

func TestDelete(t *testing.T) {
	for _, tc := range []struct {
		name, records   string
		fail, wantError bool
		wantDeletes     int
	}{
		{"删除源站解析保留邮件", `[{"id":"record","type":"A","content":"203.0.113.10"},{"id":"mail","type":"MX","content":"mail.example.com"}]`, false, false, 1},
		{"已删除可重试", `[]`, false, false, 0},
		{"不删除其他地址", `[{"id":"record","type":"A","content":"203.0.113.20"}]`, false, true, 0},
		{"多条记录先拒绝", `[{"id":"one","type":"A","content":"203.0.113.10"},{"id":"two","type":"A","content":"203.0.113.10"}]`, false, true, 0},
		{"删除失败", `[{"id":"record","type":"A","content":"203.0.113.10"}]`, true, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deletes := 0
			c := New(config.Cloudflare{APIToken: "test-token"}, "203.0.113.10")
			c.http.Transport = handlerTransport{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/zones"):
					fmt.Fprint(w, `{"success":true,"result":[{"id":"zone","name":"example.com"}]}`)
				case r.Method == "GET":
					if r.URL.Query().Get("name") != "example.com" {
						t.Fatal("删除范围错误")
					}
					fmt.Fprintf(w, `{"success":true,"result":%s}`, tc.records)
				case r.Method == "DELETE":
					if !strings.HasSuffix(r.URL.Path, "/dns_records/record") {
						t.Fatal("删除了非目标记录")
					}
					deletes++
					if tc.fail {
						w.WriteHeader(403)
						fmt.Fprint(w, `{"success":false}`)
						return
					}
					fmt.Fprint(w, `{"success":true,"result":{"id":"record"}}`)
				default:
					t.Fatal("删除不应修改其他设置")
				}
			})}
			err := c.Delete(context.Background(), "example.com")
			if (err != nil) != tc.wantError || deletes != tc.wantDeletes {
				t.Fatalf("删除次数 %d，错误 %v", deletes, err)
			}
		})
	}
}
