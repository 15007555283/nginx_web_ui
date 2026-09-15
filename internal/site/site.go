package site

import (
	"errors"
	"net/url"
	"nginx_web_ui/internal/auth"
	"nginx_web_ui/internal/store"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Site struct {
	SSL           bool      `json:"ssl"`
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	PrimaryDomain string    `json:"primary_domain"`
	Domains       []string  `json:"domains"`
	Type          string    `json:"type"`
	RedirectURL   string    `json:"redirect_url"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}
type Input struct {
	SSL           bool     `json:"ssl"`
	Name          string   `json:"name"`
	PrimaryDomain string   `json:"primary_domain"`
	Domains       []string `json:"domains"`
	Type          string   `json:"type"`
	RedirectURL   string   `json:"redirect_url"`
	Enabled       bool     `json:"enabled"`
}

var ErrNotFound = errors.New("站点不存在")
var domainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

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
		u, e := url.Parse(in.RedirectURL)
		if e != nil || u == nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || len(in.RedirectURL) > 4096 {
			return in, errors.New("跳转地址必须是完整的 HTTP/HTTPS URL")
		}
		if strings.ContainsAny(in.RedirectURL, "\r\n\t ;{}$\\\"'`") {
			return in, errors.New("跳转地址包含不安全字符，请使用 URL 编码")
		}
		for _, r := range in.RedirectURL {
			if r < 32 || r == 127 {
				return in, errors.New("跳转地址包含控制字符")
			}
		}
	case "static":
		in.RedirectURL = ""
	default:
		return in, errors.New("站点类型仅支持 redirect/static")
	}
	return in, nil
}

type Service struct {
	Mu   sync.Mutex
	Rows *store.Store[Site]
}

func New(s *store.Store[Site]) *Service  { return &Service{Rows: s} }
func (s *Service) List() ([]Site, error) { s.Mu.Lock(); defer s.Mu.Unlock(); return s.Rows.Load() }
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
func Prepare(rows []Site, id string, in Input) (Site, error) {
	in, e := Validate(in)
	if e != nil {
		return Site{}, e
	}
	now := time.Now()
	out := Site{SSL: in.SSL, ID: id, Name: in.Name, PrimaryDomain: in.PrimaryDomain, Domains: in.Domains, Type: in.Type, RedirectURL: in.RedirectURL, Enabled: in.Enabled, CreatedAt: now, UpdatedAt: now}
	found := id == ""
	for _, v := range rows {
		if v.ID == id {
			found = true
			out.CreatedAt = v.CreatedAt
			if v.PrimaryDomain != in.PrimaryDomain {
				return out, errors.New("主域名不可修改，请删除后重建")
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
	if id == "" {
		out.ID, e = auth.ID("site_")
	}
	return out, e
}
