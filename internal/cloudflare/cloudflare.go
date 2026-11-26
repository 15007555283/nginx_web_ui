package cloudflare

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"nginx_web_ui/internal/config"
	"strings"
	"time"
)

type Client struct {
	config  config.Cloudflare
	baseURL string
	http    *http.Client
}

func New(c config.Cloudflare, publicIP string) *Client {
	if publicIP != "" {
		c.OriginIP = publicIP
	}
	return &Client{config: c, baseURL: "https://api.cloudflare.com/client/v4", http: &http.Client{Timeout: 20 * time.Second}}
}

// 同步标记仅取决于域名级配置，不包含 Token 或站点路径。
func (c *Client) SyncKey(ssl bool) string {
	if !c.config.Active() {
		return "disabled"
	}
	proxied, ttl := c.dnsSettings(ssl)
	settings := fmt.Sprintf("%q|%q|%t|%d|%t", c.config.AccountID, c.config.OriginIP, proxied, ttl, ssl)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(settings)))
}

func (c *Client) dnsSettings(ssl bool) (bool, int) {
	proxied, ttl := c.config.Proxied || ssl, c.config.TTL
	if proxied || ttl == 0 {
		ttl = 1
	}
	return proxied, ttl
}

func (c *Client) request(ctx context.Context, method, path string, body, out any) error {
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(data))
	if err != nil {
		return errors.New("无法构造 Cloudflare 请求")
	}
	req.Header.Set("Authorization", "Bearer "+c.config.APIToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return errors.New("Cloudflare 请求失败或超时，请检查网络后重试")
	}
	defer res.Body.Close()
	var envelope struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
		Errors  []struct {
			Code int `json:"code"`
		} `json:"errors"`
		Info struct {
			Total int `json:"total_count"`
		} `json:"result_info"`
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&envelope); err != nil {
		return fmt.Errorf("Cloudflare 响应无效（HTTP %d）", res.StatusCode)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || !envelope.Success {
		code := 0
		if len(envelope.Errors) > 0 {
			code = envelope.Errors[0].Code
		}
		// 不回显远端响应，避免密钥或账户信息进入审计日志。
		return fmt.Errorf("Cloudflare API 失败（HTTP %d，错误码 %d），请检查 Token 权限和域名配置", res.StatusCode, code)
	}
	if envelope.Info.Total > 100 {
		return errors.New("同名记录过多，请先在 Cloudflare 整理记录")
	}
	if out != nil {
		return json.Unmarshal(envelope.Result, out)
	}
	return nil
}

type dnsRecord struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Content string `json:"content"`
}

func (c *Client) records(ctx context.Context, domain string) (string, []dnsRecord, error) {
	zoneID := ""
	for name := domain; strings.Contains(name, "."); name = strings.SplitN(name, ".", 2)[1] {
		var zones []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		query := url.Values{"name": {name}, "status": {"active"}, "per_page": {"100"}}
		if c.config.AccountID != "" {
			query.Set("account.id", c.config.AccountID)
		}
		if err := c.request(ctx, "GET", "/zones?"+query.Encode(), nil, &zones); err != nil {
			return "", nil, err
		}
		for _, z := range zones {
			if z.Name == name {
				zoneID = z.ID
				break
			}
		}
		if zoneID != "" {
			break
		}
	}
	if zoneID == "" {
		return "", nil, errors.New("未找到主域名所属的活动 Zone，请检查 Cloudflare 托管状态和 Token 权限")
	}
	base := "/zones/" + url.PathEscape(zoneID)
	var records []dnsRecord
	if err := c.request(ctx, "GET", base+"/dns_records?name="+url.QueryEscape(domain)+"&per_page=100", nil, &records); err != nil {
		return "", nil, err
	}
	return base, records, nil
}

// 保存站点时按主域名幂等同步；不删除其他域名或邮件等记录。
func (c *Client) Sync(ctx context.Context, domain string, ssl bool) error {
	if !c.config.Active() {
		return nil
	}
	ip := net.ParseIP(c.config.OriginIP)
	if ip == nil {
		return errors.New("Cloudflare public_ip 无效")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	base, records, err := c.records(ctx, domain)
	if err != nil {
		return err
	}
	recordID := ""
	for _, record := range records {
		if record.Type != "A" && record.Type != "AAAA" && record.Type != "CNAME" {
			continue
		}
		if recordID != "" {
			return errors.New("主域名存在多条 A/AAAA/CNAME 记录，请先整理为一条，避免覆盖多线路解析")
		}
		recordID = record.ID
	}
	kind := "AAAA"
	if ip.To4() != nil {
		kind = "A"
	}
	method, path := "POST", base+"/dns_records"
	if recordID != "" {
		method, path = "PATCH", path+"/"+url.PathEscape(recordID)
	}
	proxied, ttl := c.dnsSettings(ssl)
	if err := c.request(ctx, method, path, map[string]any{"type": kind, "name": domain, "content": ip.String(), "ttl": ttl, "proxied": proxied}, nil); err != nil {
		return err
	}
	if ssl {
		if err := c.request(ctx, "PATCH", base+"/settings/ssl", map[string]string{"value": "flexible"}, nil); err != nil {
			return fmt.Errorf("DNS 已同步，但 Zone SSL 设置失败：%w", err)
		}
	}
	return nil
}

// 只删除主域名指向本源站的地址记录，邮件记录及其他域名不受影响。
func (c *Client) Delete(ctx context.Context, domain string) error {
	if !c.config.Active() {
		return nil
	}
	ip := net.ParseIP(c.config.OriginIP)
	if ip == nil {
		return errors.New("Cloudflare public_ip 无效")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	base, records, err := c.records(ctx, domain)
	if err != nil {
		return err
	}
	recordID := ""
	for _, record := range records {
		if record.Type != "A" && record.Type != "AAAA" && record.Type != "CNAME" {
			continue
		}
		if recordID != "" {
			return errors.New("主域名存在多条地址记录，请先在 Cloudflare 确认，未删除任何记录")
		}
		if !ip.Equal(net.ParseIP(record.Content)) {
			return errors.New("主域名解析已指向其他地址，未自动删除，请先在 Cloudflare 确认")
		}
		recordID = record.ID
	}
	if recordID == "" {
		return nil
	}
	return c.request(ctx, "DELETE", base+"/dns_records/"+url.PathEscape(recordID), nil, nil)
}
