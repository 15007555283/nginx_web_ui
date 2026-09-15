package nginx

import (
	"errors"
	"fmt"
	"nginx_web_ui/internal/site"
	"os"
	"path/filepath"
	"regexp"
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
	if len(tokens) < 4 || tokens[0] != "server" || tokens[1] != "{" || tokens[len(tokens)-1] != "}" {
		return in, errors.New("仅支持单个 server 块")
	}
	tokens = tokens[2 : len(tokens)-1]
	directives := map[string][]string{}
	for len(tokens) > 0 {
		key := tokens[0]
		if _, exists := directives[key]; exists {
			return in, errors.New("不支持重复指令: " + key)
		}
		if key == "location" {
			expected := []string{"location", "/", "{", "try_files", "$uri", "$uri/", "=404", ";", "}"}
			if len(tokens) < len(expected) || strings.Join(tokens[:len(expected)], "\x00") != strings.Join(expected, "\x00") {
				return in, errors.New("不支持此 location 规则")
			}
			directives[key] = []string{}
			tokens = tokens[len(expected):]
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
	if ret, ok := directives["return"]; ok {
		if len(directives) != 3 || len(ret) != 2 || ret[0] != "302" {
			return in, errors.New("仅支持纯 302 跳转配置")
		}
		in.Type, in.RedirectURL = "redirect", ret[1]
	} else {
		if len(directives) != 5 || len(directives["root"]) != 1 || directives["root"][0] != filepath.Join(wwwroot, in.PrimaryDomain) || strings.Join(directives["index"], " ") != "index.html" {
			return in, errors.New("静态配置须使用站点根目录、index.html 和标准 try_files 规则")
		}
		if _, ok := directives["location"]; !ok {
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
				if base == row.PrimaryDomain+".conf" {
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
			rows = append(rows, next)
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
