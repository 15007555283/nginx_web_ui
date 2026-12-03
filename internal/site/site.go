package site

import (
	"errors"
	"fmt"
	"net/url"
	"nginx_web_ui/internal/auth"
	"nginx_web_ui/internal/store"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type RedirectRule struct {
	Name          string `json:"name,omitempty"`
	Path          string `json:"path"`
	Target        string `json:"target"`
	PreserveQuery bool   `json:"preserve_query"`
	SortOrder     int64  `json:"sort_order,omitempty"`
}

// 本地配置删除后，仅保留重试 DNS 所需的原账户和源站范围。
type DNSCleanup struct {
	AccountID string `json:"account_id"`
	OriginIP  string `json:"origin_ip"`
}

type Site struct {
	SSL               bool           `json:"ssl"`
	ID                string         `json:"id"`
	Name              string         `json:"name"`
	PrimaryDomain     string         `json:"primary_domain"`
	Domains           []string       `json:"domains"`
	Type              string         `json:"type"`
	RedirectURL       string         `json:"redirect_url"`
	PreserveQuery     bool           `json:"preserve_query"`
	RedirectRules     []RedirectRule `json:"redirect_rules,omitempty"`
	SortOrder         int64          `json:"sort_order,omitempty"`
	CloudflareSyncKey string         `json:"cloudflare_sync_key,omitempty"`
	PendingDNS        *DNSCleanup    `json:"pending_dns,omitempty"`
	Enabled           bool           `json:"enabled"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
}
type Input struct {
	SSL               bool           `json:"ssl"`
	Name              string         `json:"name"`
	PrimaryDomain     string         `json:"primary_domain"`
	Domains           []string       `json:"domains"`
	Type              string         `json:"type"`
	RedirectURL       string         `json:"redirect_url"`
	PreserveQuery     bool           `json:"preserve_query"`
	RedirectRules     []RedirectRule `json:"redirect_rules"`
	CloudflareSyncKey string         `json:"-"`
	Enabled           bool           `json:"enabled"`
}

func (s Site) Input() Input {
	return Input{
		Name: s.Name, PrimaryDomain: s.PrimaryDomain, Domains: s.Domains,
		Type: s.Type, RedirectURL: s.RedirectURL, PreserveQuery: s.PreserveQuery, RedirectRules: s.RedirectRules,
		Enabled: s.Enabled, SSL: s.SSL, CloudflareSyncKey: s.CloudflareSyncKey,
	}
}

var ErrNotFound = errors.New("站点不存在")
var domainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var pathPattern = regexp.MustCompile(`^/[\pL\pN._~/-]*$`)
var redirectQueryEscapes = strings.NewReplacer("{", "%7B", "}", "%7D", `\&`, "&")

const maxRedirectURLBytes = 16 * 1024

func ValidDomain(domain string) bool {
	if len(domain) > 253 || strings.Contains(domain, "..") || !strings.Contains(domain, ".") {
		return false
	}
	for _, part := range strings.Split(domain, ".") {
		if !domainPattern.MatchString(part) {
			return false
		}
	}
	return true
}
func Validate(in Input) (Input, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.PrimaryDomain = strings.ToLower(in.PrimaryDomain)
	if in.Name == "" || len(in.Name) > 120 {
		return in, errors.New("站点名称不能为空且不超过 120 字节")
	}
	if !ValidDomain(in.PrimaryDomain) {
		return in, errors.New("主域名无效，请使用标准域名或 Punycode")
	}
	if len(in.Domains) > 100 {
		return in, errors.New("每个站点最多 100 个域名")
	}
	domains := []string{in.PrimaryDomain}
	seen := map[string]bool{in.PrimaryDomain: true}
	for _, d := range in.Domains {
		d = strings.ToLower(d)
		if !ValidDomain(d) {
			return in, errors.New("域名无效")
		}
		if !seen[d] {
			seen[d] = true
			domains = append(domains, d)
		}
	}
	if len(domains) > 100 {
		return in, errors.New("每个站点最多 100 个域名")
	}
	in.Domains = domains
	switch in.Type {
	case "redirect":
		if in.RedirectURL != "" {
			target, err := normalizeRedirectURL(in.RedirectURL)
			if err != nil {
				return in, err
			}
			in.RedirectURL = target
		}
		paths := make(map[string]bool, len(in.RedirectRules))
		for i, rule := range in.RedirectRules {
			in.RedirectRules[i].Name = strings.TrimSpace(rule.Name)
			if len(in.RedirectRules[i].Name) > 120 {
				return in, fmt.Errorf("第 %d 条路径的站点名称不能超过 120 字节", i+1)
			}
			if !pathPattern.MatchString(rule.Path) || len(rule.Path) > 4096 || strings.Contains(rule.Path, "//") || strings.Contains(rule.Path+"/", "/./") || strings.Contains(rule.Path+"/", "/../") {
				return in, fmt.Errorf("第 %d 条来源路径无效，请填写以 / 开头的路径，例如 /10009", i+1)
			}
			if paths[rule.Path] {
				return in, fmt.Errorf("来源路径重复：%s", rule.Path)
			}
			paths[rule.Path] = true
			target, err := normalizeRedirectURL(rule.Target)
			if err != nil {
				return in, fmt.Errorf("路径 %s：%w", rule.Path, err)
			}
			in.RedirectRules[i].Target = target
		}
	case "static":
		in.RedirectURL = ""
		in.RedirectRules = nil
	default:
		return in, errors.New("站点类型仅支持 redirect/static")
	}
	if in.RedirectURL == "" {
		in.PreserveQuery = false
	}
	return in, nil
}

func normalizeRedirectURL(target string) (string, error) {
	u, err := url.Parse(target)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return "", errors.New("跳转地址必须是完整的 HTTP/HTTPS URL")
	}
	// 只处理查询中的广告占位符和 Markdown 转义，避免重复编码嵌套的跳转地址。
	if query := redirectQueryEscapes.Replace(u.RawQuery); query != u.RawQuery {
		start := strings.IndexByte(target, '?') + 1
		target = target[:start] + query + target[start+len(u.RawQuery):]
	}
	if len(target) > maxRedirectURLBytes {
		return "", fmt.Errorf("跳转地址编码后不能超过 %d 字节", maxRedirectURLBytes)
	}
	if strings.ContainsAny(target, " ;{}$\\\"'`") {
		return "", errors.New("跳转地址包含不安全字符，请使用 URL 编码")
	}
	for _, r := range target {
		if r < 32 || r == 127 {
			return "", errors.New("跳转地址包含控制字符")
		}
	}
	return target, nil
}

type Service struct {
	Mu   sync.Mutex
	Rows *store.Store[Site]
}

func New(s *store.Store[Site]) *Service { return &Service{Rows: s} }
func (s *Service) List() ([]Site, error) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	rows, err := s.Rows.Load()
	return slices.DeleteFunc(rows, func(v Site) bool { return v.PendingDNS != nil }), err
}
func (s *Service) DNSCleanups() ([]Site, error) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	rows, err := s.Rows.Load()
	return slices.DeleteFunc(rows, func(v Site) bool { return v.PendingDNS == nil }), err
}
func (s *Service) FinishDNSCleanup(id string) error {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	return s.Rows.Delete(func(v Site) bool { return v.ID == id && v.PendingDNS != nil })
}

// 域名被重新接管时，与新站点在同一次 JSON 提交中撤销旧清理任务。
func CancelDNSCleanups(rows []Site, domains []string) []Site {
	return slices.DeleteFunc(rows, func(v Site) bool {
		return v.PendingDNS != nil && slices.Contains(domains, v.PrimaryDomain)
	})
}
func (s *Service) Get(id string) (Site, error) {
	rows, e := s.List()
	if e != nil {
		return Site{}, e
	}
	for _, v := range rows {
		if v.ID == id {
			return v, nil
		}
	}
	return Site{}, ErrNotFound
}
func (s *Service) SetCloudflareSyncKey(id, key string) error {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	return s.Rows.Update(func(rows []Site) ([]Site, error) {
		for i := range rows {
			if rows[i].ID == id {
				rows[i].CloudflareSyncKey = key
				return rows, nil
			}
		}
		return nil, ErrNotFound
	})
}
func Prepare(rows []Site, id string, in Input) (Site, error) {
	in, e := Validate(in)
	if e != nil {
		return Site{}, e
	}
	now := time.Now()
	out := Site{SSL: in.SSL, ID: id, Name: in.Name, PrimaryDomain: in.PrimaryDomain, Domains: in.Domains, Type: in.Type, RedirectURL: in.RedirectURL, Enabled: in.Enabled, CreatedAt: now, UpdatedAt: now}
	out.RedirectRules = slices.Clone(in.RedirectRules)
	out.PreserveQuery = in.PreserveQuery
	out.CloudflareSyncKey = in.CloudflareSyncKey
	found := id == ""
	var previous Site
	for _, v := range rows {
		if v.PendingDNS != nil {
			continue
		}
		if v.ID == id {
			found = true
			previous = v
			out.CreatedAt = v.CreatedAt
			if v.PrimaryDomain != in.PrimaryDomain {
				return out, errors.New("主域名不可修改，请删除后重建")
			}
			// 旧客户端可能只提交路径和目标。沿用对应行原来的名称，包括旧记录继承的站点名。
			names := make(map[string]string, len(v.RedirectRules))
			for _, rule := range v.RedirectRules {
				name := rule.Name
				if name == "" && v.Name != out.Name {
					name = v.Name
				}
				names[rule.Path] = name
			}
			for i, rule := range out.RedirectRules {
				if rule.Name == "" {
					out.RedirectRules[i].Name = names[rule.Path]
				}
			}
			continue
		}
		for _, d := range v.Domains {
			for _, newDomain := range in.Domains {
				if d == newDomain {
					return out, errors.New("域名已被其他站点占用: " + d)
				}
			}
		}
	}
	if !found {
		return out, ErrNotFound
	}
	out.assignRowOrder(previous, now.UnixMicro())
	if id == "" {
		out.ID, e = auth.ID("site_")
	}
	return out, e
}
