package nginx

import (
	"fmt"
	"nginx_web_ui/internal/site"
	"path/filepath"
	"strings"
	"unicode/utf8"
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

func redirectPartName(index int) string {
	return fmt.Sprintf("$nginx_web_ui_redirect_%d", index)
}

// Nginx 配置解析器的单个参数缓冲区为 4096 字节，长目标分段赋值后再拼接。
func redirectReturn(expr, indent string) string {
	const partSize = 4000
	var config, refs strings.Builder
	if len(expr) > partSize {
		for i := 0; len(expr) > 0; i++ {
			end := min(len(expr), partSize)
			// 每段必须是完整的 UTF-8 文本，且不能拆开程序插入的 $args。
			for end < len(expr) && !utf8.RuneStart(expr[end]) {
				end++
			}
			if pos := strings.LastIndexByte(expr[:end], '$'); pos >= 0 && end-pos < len("$args") {
				end = pos + len("$args")
			}
			name := redirectPartName(i)
			fmt.Fprintf(&config, "%sset %s \"%s\";\n", indent, name, expr[:end])
			refs.WriteString(name)
			expr = expr[end:]
		}
		expr = refs.String()
	}
	fmt.Fprintf(&config, "%sreturn 302 \"%s\";\n", indent, expr)
	return config.String()
}

func redirectDirectives(target string, preserveQuery bool, indent string) string {
	if target == "" {
		return indent + "return 404;\n"
	}
	// 目标已通过 site.Validate，表达式中只有程序插入的 $args 可被展开。
	fallback := redirectReturn(target, indent)
	if !preserveQuery {
		return fallback
	}
	return indent + "if ($is_args) {\n" + redirectReturn(targetWithArgs(target), indent+"    ") + indent + "}\n" + fallback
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
