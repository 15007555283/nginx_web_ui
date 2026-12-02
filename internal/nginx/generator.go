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

// 保留目标的固定参数和锚点，来源参数由 Nginx 原样插入。
func targetWithArgs(target string) string {
	base, fragment, hasFragment := strings.Cut(target, "#")
	_, query, hasQuery := strings.Cut(base, "?")
	separator := "?"
	if hasQuery {
		separator = "&"
		if query == "" || strings.HasSuffix(query, "&") {
			separator = ""
		}
	}
	result := base + separator + "$args"
	if hasFragment {
		result += "#" + fragment
	}
	return result
}

func redirectDirectives(target string, preserveQuery bool, indent string) string {
	if target == "" {
		return indent + "return 404;\n"
	}
	fallback := indent + "return 302 " + quote(target) + ";\n"
	if !preserveQuery {
		return fallback
	}
	// target 已由 site.Validate 校验，表达式中只有程序插入的 $args 可被展开。
	return indent + "if ($is_args) {\n" + indent + "    return 302 \"" + targetWithArgs(target) + "\";\n" + indent + "}\n" + fallback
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
			fmt.Fprintf(&locations, "    location = %s {\n%s    }\n", quote(rule.Path), redirectDirectives(rule.Target, rule.PreserveQuery, "        "))
		}
		fmt.Fprintf(&locations, "    location / {\n%s    }\n", redirectDirectives(in.RedirectURL, in.PreserveQuery, "        "))
		body = locations.String()
	} else if in.Type == "redirect" {
		body = redirectDirectives(in.RedirectURL, in.PreserveQuery, "    ")
	} else {
		body = fmt.Sprintf("    root %s;\n    index index.html;\n    location / {\n        try_files $uri $uri/ =404;\n    }\n", quote(filepath.Join(wwwroot, in.PrimaryDomain)))
	}
	return []byte("# 由 nginx_web_ui 管理\nserver {\n    listen 80;\n    server_name " + strings.Join(in.Domains, " ") + ";\n" + body + "}\n"), nil
}
