package nginx

import (
	"fmt"
	"nginx_web_ui/internal/site"
	"path/filepath"
	"strings"
)

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`).Replace(s) + `"`
}
func Generate(s site.Site, wwwroot string) ([]byte, error) {
	in, e := site.Validate(site.Input{Name: s.Name, PrimaryDomain: s.PrimaryDomain, Domains: s.Domains, Type: s.Type, RedirectURL: s.RedirectURL, Enabled: s.Enabled})
	if e != nil {
		return nil, e
	}
	var body string
	if in.Type == "redirect" {
		body = "    return 302 " + quote(in.RedirectURL) + ";\n"
	} else {
		body = fmt.Sprintf("    root %s;\n    index index.html;\n    location / {\n        try_files $uri $uri/ =404;\n    }\n", quote(filepath.Join(wwwroot, in.PrimaryDomain)))
	}
	return []byte("# 由 nginx_web_ui 管理\nserver {\n    listen 80;\n    server_name " + strings.Join(in.Domains, " ") + ";\n" + body + "}\n"), nil
}
