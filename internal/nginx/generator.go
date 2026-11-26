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
	in, e := site.Validate(s.Input())
	if e != nil {
		return nil, e
	}
	var body string
	if len(in.RedirectRules) > 0 {
		var locations strings.Builder
		for _, rule := range in.RedirectRules {
			fmt.Fprintf(&locations, "    location = %s {\n        return 302 %s;\n    }\n", quote(rule.Path), quote(rule.Target))
		}
		fallback := "return 404;"
		if in.RedirectURL != "" {
			fallback = "return 302 " + quote(in.RedirectURL) + ";"
		}
		fmt.Fprintf(&locations, "    location / {\n        %s\n    }\n", fallback)
		body = locations.String()
	} else if in.Type == "redirect" {
		body = "    return 404;\n"
		if in.RedirectURL != "" {
			body = "    return 302 " + quote(in.RedirectURL) + ";\n"
		}
	} else {
		body = fmt.Sprintf("    root %s;\n    index index.html;\n    location / {\n        try_files $uri $uri/ =404;\n    }\n", quote(filepath.Join(wwwroot, in.PrimaryDomain)))
	}
	return []byte("# 由 nginx_web_ui 管理\nserver {\n    listen 80;\n    server_name " + strings.Join(in.Domains, " ") + ";\n" + body + "}\n"), nil
}
