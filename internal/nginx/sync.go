package nginx

import (
	"errors"
	"fmt"
	"nginx_web_ui/internal/site"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type SyncItem struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}
type SyncResult struct {
	Imported int        `json:"imported"`
	Skipped  []SyncItem `json:"skipped"`
}

// 只接受控制台能够完整表达的配置；未知指令必须拒绝，避免后续编辑丢失行为。
var configToken = regexp.MustCompile(`^(?:\s+|#[^\n]*(?:\n|$)|"[^"\\\r\n]*"|'[^'\\\r\n]*'|[{};]|[^\s{};#"'\\]+)`)

// 只还原连续赋值且由紧随其后的 302 按原顺序使用的跳转片段。
func collapseRedirectParts(tokens []string) ([]string, error) {
	out := tokens[:0]
	for len(tokens) > 0 {
		if tokens[0] != "set" {
			out = append(out, tokens[0])
			tokens = tokens[1:]
			continue
		}
		var expr, refs strings.Builder
		for i := 0; len(tokens) > 0 && tokens[0] == "set"; i++ {
			if len(tokens) < 4 || tokens[1] != redirectPartName(i) || tokens[3] != ";" ||
				strings.Contains(strings.ReplaceAll(tokens[2], "$args", ""), "$") {
				return nil, errors.New("不支持此跳转变量赋值")
			}
			refs.WriteString(tokens[1])
			expr.WriteString(tokens[2])
			tokens = tokens[4:]
		}
		if len(tokens) < 4 || !slices.Equal(tokens[:4], []string{"return", "302", refs.String(), ";"}) {
			return nil, errors.New("跳转片段与 302 返回目标不一致")
		}
		out = append(out, "return", "302", expr.String(), ";")
		tokens = tokens[4:]
	}
	return out, nil
}

// 只有条件分支和无参数分支指向同一目标时，才能还原成面板的参数选项。
func readQueryGuard(tokens []string) ([]string, bool, error) {
	if len(tokens) == 0 || tokens[0] != "if" {
		return tokens, false, nil
	}
	if len(tokens) < 12 || !slices.Equal(tokens[:5], []string{"if", "($is_args)", "{", "return", "302"}) ||
		!slices.Equal(tokens[6:10], []string{";", "}", "return", "302"}) || tokens[11] != ";" ||
		tokens[5] != targetWithArgs(tokens[10]) {
		return nil, false, errors.New("不支持此条件跳转")
	}
	return tokens[8:], true, nil
}

func parseSite(data []byte, filename, wwwroot string) (site.Input, error) {
	in := site.Input{Enabled: !strings.HasSuffix(filename, ".disabled")}
	var tokens []string
	for rest := string(data); rest != ""; {
		t := configToken.FindString(rest)
		if t == "" {
			return in, errors.New("包含不支持的转义或引号语法")
		}
		rest = rest[len(t):]
		if strings.TrimSpace(t) == "" || t[0] == '#' {
			continue
		}
		if t[0] == '"' || t[0] == '\'' {
			t = t[1 : len(t)-1]
		}
		tokens = append(tokens, t)
	}
	tokens, err := collapseRedirectParts(tokens)
	if err != nil {
		return in, err
	}
	if len(tokens) < 4 || tokens[0] != "server" || tokens[1] != "{" || tokens[len(tokens)-1] != "}" {
		return in, errors.New("仅支持单个 server 块")
	}
	tokens = tokens[2 : len(tokens)-1]
	directives := map[string][]string{}
	for len(tokens) > 0 {
		if tokens[0] == "if" {
			var err error
			tokens, in.PreserveQuery, err = readQueryGuard(tokens)
			if err != nil {
				return in, err
			}
		}
		key := tokens[0]
		if len(tokens) >= 3 && key == "location" && tokens[1] == "=" {
			if len(tokens) < 4 || tokens[3] != "{" {
				return in, errors.New("无效的精确路径配置")
			}
			body, preserve, err := readQueryGuard(tokens[4:])
			if err != nil {
				return in, err
			}
			if len(body) < 5 || !slices.Equal(body[:2], []string{"return", "302"}) || body[3] != ";" || body[4] != "}" {
				return in, errors.New("精确路径仅支持单条 302 跳转")
			}
			in.RedirectRules = append(in.RedirectRules, site.RedirectRule{Path: tokens[2], Target: body[2], PreserveQuery: preserve})
			tokens = body[5:]
			continue
		}
		if _, exists := directives[key]; exists {
			return in, errors.New("不支持重复指令: " + key)
		}
		if key == "location" {
			if len(tokens) < 3 || tokens[1] != "/" || tokens[2] != "{" {
				return in, errors.New("不支持此 location 规则")
			}
			body, preserve, err := readQueryGuard(tokens[3:])
			if err != nil {
				return in, err
			}
			end := slices.Index(body, "}")
			if end < 0 {
				return in, errors.New("location 规则未闭合")
			}
			in.PreserveQuery = preserve
			directives[key] = body[:end]
			tokens = body[end+1:]
			continue
		}
		switch key {
		case "listen", "server_name", "return", "root", "index":
		default:
			return in, errors.New("不支持的指令: " + key)
		}
		end := 1
		for end < len(tokens) && tokens[end] != ";" {
			if tokens[end] == "{" || tokens[end] == "}" {
				return in, errors.New("包含额外配置块")
			}
			end++
		}
		if end == len(tokens) {
			return in, errors.New("指令缺少分号")
		}
		directives[key] = tokens[1:end]
		tokens = tokens[end+1:]
	}
	if strings.Join(directives["listen"], " ") != "80" {
		return in, errors.New("仅支持 listen 80")
	}
	in.Domains = directives["server_name"]
	if len(in.Domains) == 0 {
		return in, errors.New("缺少 server_name")
	}
	in.PrimaryDomain = in.Domains[0]
	in.Name = in.PrimaryDomain
	if len(in.Name) > 120 {
		in.Name = "导入站点"
	}
	if filename != in.PrimaryDomain+".conf" && filename != in.PrimaryDomain+".conf.disabled" {
		return in, errors.New("文件名须为主域名.conf 或主域名.conf.disabled")
	}
	location := directives["location"]
	if len(in.RedirectRules) > 0 {
		if len(directives) != 3 || location == nil {
			return in, errors.New("路径跳转配置须包含默认 location /")
		}
		in.Type = "redirect"
		if len(location) == 4 && location[0] == "return" && location[1] == "302" && location[2] != "" && location[3] == ";" {
			in.RedirectURL = location[2]
		} else if !slices.Equal(location, []string{"return", "404", ";"}) {
			return in, errors.New("默认路径仅支持 302 跳转或返回 404")
		}
	} else if ret, ok := directives["return"]; ok {
		if len(directives) != 3 {
			return in, errors.New("跳转站点含有额外指令")
		}
		in.Type = "redirect"
		if len(ret) == 2 && ret[0] == "302" && ret[1] != "" {
			in.RedirectURL = ret[1]
		} else if !slices.Equal(ret, []string{"404"}) {
			return in, errors.New("仅支持 302 跳转或返回 404")
		}
	} else {
		if len(directives) != 5 || len(directives["root"]) != 1 || directives["root"][0] != filepath.Join(wwwroot, in.PrimaryDomain) || strings.Join(directives["index"], " ") != "index.html" {
			return in, errors.New("静态配置须使用站点根目录、index.html 和标准 try_files 规则")
		}
		if !slices.Equal(location, []string{"try_files", "$uri", "$uri/", "=404", ";"}) {
			return in, errors.New("缺少标准 location 规则")
		}
		in.Type = "static"
	}
	return site.Validate(in)
}

// 手动同步只补充未管理站点，不改写 Nginx、不删除或覆盖已有 JSON 记录。
func (m *Manager) Sync() (SyncResult, error) {
	m.Sites.Mu.Lock()
	defer m.Sites.Mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	result := SyncResult{Skipped: []SyncItem{}}
	rows, err := m.Sites.Rows.Load()
	if err != nil {
		return result, err
	}
	entries, err := os.ReadDir(m.Config.Nginx.ConfigDir)
	if err != nil {
		return result, err
	}
	names := map[string]bool{}
	for _, entry := range entries {
		names[entry.Name()] = true
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".conf") && !strings.HasSuffix(name, ".conf.disabled") {
			continue
		}
		reason := func() error {
			base := strings.TrimSuffix(name, ".disabled")
			if names[base] && names[base+".disabled"] {
				return errors.New("启用与禁用配置同时存在")
			}
			for _, row := range rows {
				if row.PendingDNS == nil && base == row.PrimaryDomain+".conf" {
					return errors.New("已在站点列表中，保留现有记录")
				}
			}
			info, e := entry.Info()
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() || info.Size() > 1<<20 {
				return errors.New("仅支持不超过 1 MB 的普通文件")
			}
			data, e := os.ReadFile(filepath.Join(m.Config.Nginx.ConfigDir, name))
			if e != nil {
				return e
			}
			in, e := parseSite(data, name, m.Config.Storage.WWWRoot)
			if e != nil {
				return e
			}
			if in.Type == "static" {
				info, e := os.Lstat(filepath.Join(m.Config.Storage.WWWRoot, in.PrimaryDomain))
				if e != nil && !errors.Is(e, os.ErrNotExist) {
					return e
				}
				if e == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
					return errors.New("静态站点目录不是普通目录")
				}
			}
			next, e := site.Prepare(rows, "", in)
			if e != nil {
				return e
			}
			rows = append(site.CancelDNSCleanups(rows, next.Domains), next)
			result.Imported++
			return nil
		}()
		if reason != nil {
			result.Skipped = append(result.Skipped, SyncItem{File: name, Reason: reason.Error()})
		}
	}
	if result.Imported > 0 {
		if err = m.Sites.Rows.Save(rows); err != nil {
			return SyncResult{}, fmt.Errorf("保存同步站点失败: %w", err)
		}
	}
	return result, nil
}
