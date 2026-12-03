package site

import (
	"strings"
	"testing"
)

func TestTrackingRedirectURL(t *testing.T) {
	const prefix = "https://app.adjust.com/example?campaign="
	const nested = "https%3A%2F%2Fplay.google.com%2Fstore%2Fapps%2Fdetails%3Fid%3Dcom.example%26referrer%3D%7B%22utm%22:%20%22test%22%7D"
	const raw = prefix + "{{campaign.name}}%20%28{{campaign.id}}%29&adgroup={{adset.name}}&creative={{ad.id}}&redirect=" + nested + "#store"
	const want = prefix + "%7B%7Bcampaign.name%7D%7D%20%28%7B%7Bcampaign.id%7D%7D%29&adgroup=%7B%7Badset.name%7D%7D&creative=%7B%7Bad.id%7D%7D&redirect=" + nested + "#store"
	for _, target := range []string{raw, strings.ReplaceAll(raw, "&", `\&`), want} {
		in := Input{Name: "推广", PrimaryDomain: "example.com", Type: "redirect", RedirectURL: target,
			RedirectRules: []RedirectRule{{Path: "/ad", Target: target}}}
		s, err := Prepare(nil, "", in)
		if err != nil || s.RedirectURL != want || s.RedirectRules[0].Target != want {
			t.Fatalf("推广链接保存有误：%+v，%v", s, err)
		}
	}
	for _, unsafe := range []string{"?x={{name}}$host", "?x={{name}};test", "?x={{name}}\n", `?x=\test`, "#x={{name}}$host"} {
		if _, err := normalizeRedirectURL("https://example.com/" + unsafe); err == nil {
			t.Errorf("错误接受跳转地址 %q", unsafe)
		}
	}
}

func TestRedirectURLSize(t *testing.T) {
	const prefix = "https://example.com/?q="
	target := prefix + strings.Repeat("x", maxRedirectURLBytes-len(prefix)-3)
	if _, err := normalizeRedirectURL(target + "{"); err != nil {
		t.Fatal(err)
	}
	if _, err := normalizeRedirectURL(target + "{x"); err == nil || !strings.Contains(err.Error(), "16384 字节") {
		t.Fatalf("编码后超长应提示字节上限：%v", err)
	}
}

func TestSites(t *testing.T) {
	in := Input{Name: "测试", PrimaryDomain: "Example.com", Domains: []string{"www.example.com"}, Type: "redirect", RedirectURL: "https://target.example.com/a?x=1&y=2", Enabled: true}
	v, e := Prepare(nil, "", in)
	if e != nil {
		t.Fatal(e)
	}
	if len(v.Domains) != 2 || v.PrimaryDomain != "example.com" {
		t.Fatal(v)
	}
	if _, e = Prepare([]Site{v}, "", in); e == nil {
		t.Fatal("重复域名")
	}
	in.PrimaryDomain = "new.example.com"
	if _, e = Prepare([]Site{v}, v.ID, in); e == nil {
		t.Fatal("修改主域名")
	}
	for _, d := range []string{"../bad", "bad/x.com", "a..com", "foo .com", "a;foo.com", "a\nb.com", "*.example.com", "-a.com"} {
		in.PrimaryDomain = d
		if _, e = Validate(in); e == nil {
			t.Fatal(d)
		}
	}
	in.PrimaryDomain = "example.com"
	for _, u := range []string{"javascript:alert(1)", "https://a.com;return 200;", "https://a.com/$host", "https://a.com/\nfoo", "https://a.com/\"x"} {
		in.RedirectURL = u
		if _, e = Validate(in); e == nil {
			t.Fatal(u)
		}
	}
}

func TestPathRedirectValidation(t *testing.T) {
	in := Input{Name: "示例", PrimaryDomain: "example.com", Type: "redirect"}
	for _, path := range []string{"", "10009", "/a?x=1", "/a#hash", "/../a", "/a/.", "//a", "/a%2fb", "/a\nb", "/$uri", "/a;"} {
		in.RedirectRules = []RedirectRule{{Path: path, Target: "https://target.example/"}}
		if _, err := Validate(in); err == nil {
			t.Fatalf("错误接受来源路径 %q", path)
		}
	}
	in.RedirectRules = []RedirectRule{{Path: "/10009", Target: "https://target.example/"}}
	in.RedirectRules = append(in.RedirectRules, in.RedirectRules[0])
	if _, err := Validate(in); err == nil {
		t.Fatal("同一站点接受了重复路径")
	}
	in.RedirectRules[1] = RedirectRule{Path: "/10010", Target: "relative"}
	if _, err := Validate(in); err == nil {
		t.Fatal("接受了无效的路径跳转目标")
	}
}
