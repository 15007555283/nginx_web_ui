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
