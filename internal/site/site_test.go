package site

import (
	"testing"
)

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
