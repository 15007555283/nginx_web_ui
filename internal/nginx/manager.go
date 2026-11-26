package nginx

import (
	"context"
	"errors"
	"fmt"
	"log"
	"nginx_web_ui/internal/config"
	"nginx_web_ui/internal/deploy"
	"nginx_web_ui/internal/site"
	"nginx_web_ui/internal/store"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type CommandError struct {
	Code   string
	Result Result
}

func (e *CommandError) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Result.Stderr) }

type Manager struct {
	mu       sync.Mutex
	Config   config.Config
	Sites    *site.Service
	Runner   Runner
	lastTest *Result
}

func New(c config.Config, s *site.Service, r Runner) *Manager {
	return &Manager{Config: c, Sites: s, Runner: r}
}
func (m *Manager) run(ctx context.Context, command string) Result {
	if m.Config.LocalMode {
		return Result{Command: command, ExitCode: 0, Skipped: true, Stdout: "本地模式：已跳过 Nginx 命令，未执行真实配置检测或服务操作。", At: time.Now()}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(m.Config.Nginx.TimeoutSeconds)*time.Second)
	defer cancel()
	return m.Runner.Run(ctx, command)
}
func (m *Manager) test(ctx context.Context) Result {
	r := m.run(ctx, m.Config.Nginx.TestCommand)
	m.lastTest = &r
	return r
}
func (m *Manager) Command(ctx context.Context, action string) (Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var r Result
	switch action {
	case "test":
		r = m.test(ctx)
	case "reload", "restart":
		r = m.test(ctx)
		if r.ExitCode != 0 {
			return r, errors.New("Nginx 配置检测失败")
		}
		command := m.Config.Nginx.ReloadCommand
		if action == "restart" {
			command = m.Config.Nginx.RestartCommand
		}
		r = m.run(ctx, command)
	default:
		return r, errors.New("未知 Nginx 操作")
	}
	if r.ExitCode != 0 {
		return r, errors.New("Nginx 命令执行失败")
	}
	return r, nil
}
func (m *Manager) Status() (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries, e := os.ReadDir(m.Config.Nginx.ConfigDir)
	if e != nil {
		return nil, e
	}
	n := 0
	for _, f := range entries {
		if !f.IsDir() && strings.HasSuffix(f.Name(), ".conf") {
			n++
		}
	}
	return map[string]any{"local_mode": m.Config.LocalMode, "config_dir": m.Config.Nginx.ConfigDir, "config_count": n, "last_test": m.lastTest, "auto_reload": m.Config.Nginx.AutoReload}, nil
}

type snapshot struct {
	path   string
	data   []byte
	mode   os.FileMode
	exists bool
}

func readSnapshot(path string) (snapshot, error) {
	s := snapshot{path: path}
	info, e := os.Lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return s, nil
	}
	if e != nil {
		return s, e
	}
	if !info.Mode().IsRegular() {
		return s, fmt.Errorf("拒绝操作非普通配置文件: %s", path)
	}
	s.exists = true
	s.mode = info.Mode().Perm()
	s.data, e = os.ReadFile(path)
	return s, e
}
func removeFile(path string) error {
	e := os.Remove(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	return e
}
func restore(snaps []snapshot) error {
	var errs []error
	for _, s := range snaps {
		var e error
		if s.exists {
			e = store.AtomicWrite(s.path, s.data, s.mode)
		} else {
			e = removeFile(s.path)
		}
		if e != nil {
			errs = append(errs, e)
		}
	}
	return errors.Join(errs...)
}

// 配置与 JSON 变更在同一事务锁内完成；失败恢复旧文件，并尽力恢复运行状态。
func (m *Manager) apply(ctx context.Context, old, next *site.Site, commit func() error) error {
	domain := ""
	if next != nil {
		domain = next.PrimaryDomain
	} else {
		domain = old.PrimaryDomain
	}
	if !site.ValidDomain(domain) {
		return errors.New("存储中的主域名无效")
	}
	base := filepath.Join(m.Config.Nginx.ConfigDir, domain+".conf")
	paths := []string{base, base + ".disabled"}
	snaps := make([]snapshot, 0, 2)
	for _, p := range paths {
		s, e := readSnapshot(p)
		if e != nil {
			return e
		}
		if old == nil && s.exists {
			return errors.New("同名配置已经存在，不能覆盖未管理的配置")
		}
		snaps = append(snaps, s)
	}
	reloaded := false
	rollback := func(cause error) error {
		re := restore(snaps)
		if re == nil && reloaded {
			r := m.run(context.Background(), m.Config.Nginx.ReloadCommand)
			if r.ExitCode != 0 {
				re = fmt.Errorf("恢复旧配置后 reload 失败: %s", r.Stderr)
			}
		}
		if re != nil {
			log.Printf("Nginx 恢复失败: %v", re)
			return errors.Join(cause, fmt.Errorf("恢复失败，需人工检查: %w", re))
		}
		return cause
	}
	if next == nil {
		for _, p := range paths {
			if e := removeFile(p); e != nil {
				return rollback(e)
			}
		}
	} else {
		b, e := Generate(*next, m.Config.Storage.WWWRoot)
		if e != nil {
			return e
		}
		target, other := base, base+".disabled"
		if !next.Enabled {
			target, other = other, target
		}
		if e = store.AtomicWrite(target, b, 0644); e != nil {
			return rollback(e)
		}
		if e = removeFile(other); e != nil {
			return rollback(e)
		}
	}
	// auto_reload=false 仅落盘，管理员通过管理页主动检测并应用。
	if m.Config.Nginx.AutoReload {
		r := m.test(ctx)
		if r.ExitCode != 0 {
			return rollback(&CommandError{Code: "NGINX_TEST_FAILED", Result: r})
		}
		reloaded = true
		r = m.run(ctx, m.Config.Nginx.ReloadCommand)
		if r.ExitCode != 0 {
			return rollback(&CommandError{Code: "NGINX_RELOAD_FAILED", Result: r})
		}
	}
	if e := commit(); e != nil {
		return rollback(e)
	}
	return nil
}
func (m *Manager) Save(ctx context.Context, id string, in site.Input) (site.Site, error) {
	m.Sites.Mu.Lock()
	defer m.Sites.Mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, e := m.Sites.Rows.Load()
	if e != nil {
		return site.Site{}, e
	}
	next, e := site.Prepare(rows, id, in)
	if e != nil {
		return next, e
	}
	var old *site.Site
	index := -1
	for i, v := range rows {
		if v.ID == id {
			copy := v
			old = &copy
			index = i
			break
		}
	}
	if next.Type == "static" && (old == nil || old.Type != "static") {
		path := filepath.Join(m.Config.Storage.WWWRoot, next.PrimaryDomain)
		if _, err := os.Lstat(path); err == nil {
			return next, errors.New("同名静态目录已经存在，不能接管未管理的文件")
		} else if !errors.Is(err, os.ErrNotExist) {
			return next, err
		}
	}
	finish := func(bool) error { return nil }
	if old != nil && old.Type == "static" && next.Type != "static" {
		finish, e = deploy.StageDelete(m.Config.Storage.WWWRoot, old.PrimaryDomain)
		if e != nil {
			return next, e
		}
	}
	e = m.apply(ctx, old, &next, func() error {
		if index < 0 {
			rows = append(rows, next)
		} else {
			rows[index] = next
		}
		return m.Sites.Rows.Save(site.CancelDNSCleanups(rows, next.Domains))
	})
	if cleanupErr := finish(e == nil); cleanupErr != nil {
		e = errors.Join(e, fmt.Errorf("静态目录恢复或清理失败: %w", cleanupErr))
	}
	return next, e
}
func (m *Manager) Enable(ctx context.Context, id string, enabled bool) (site.Site, error) {
	m.Sites.Mu.Lock()
	defer m.Sites.Mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, e := m.Sites.Rows.Load()
	if e != nil {
		return site.Site{}, e
	}
	for i, old := range rows {
		if old.ID == id && old.PendingDNS == nil {
			next := old
			next.Enabled = enabled
			next.UpdatedAt = time.Now()
			e = m.apply(ctx, &old, &next, func() error { rows[i] = next; return m.Sites.Rows.Save(rows) })
			return next, e
		}
	}
	return site.Site{}, site.ErrNotFound
}
func (m *Manager) Delete(ctx context.Context, id string) error {
	return m.DeleteLocal(ctx, id, nil)
}

// 清理意图与站点移除原子落盘，远端请求在本地事务成功后单独执行。
func (m *Manager) DeleteLocal(ctx context.Context, id string, pending *site.DNSCleanup) error {
	m.Sites.Mu.Lock()
	defer m.Sites.Mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, e := m.Sites.Rows.Load()
	if e != nil {
		return e
	}
	for i, old := range rows {
		if old.ID == id && old.PendingDNS == nil {
			finish := func(bool) error { return nil }
			if old.Type == "static" {
				finish, e = deploy.StageDelete(m.Config.Storage.WWWRoot, old.PrimaryDomain)
				if e != nil {
					return e
				}
			}
			e = m.apply(ctx, &old, nil, func() error {
				if pending != nil {
					rows[i] = site.Site{ID: old.ID, PrimaryDomain: old.PrimaryDomain, PendingDNS: pending}
				} else {
					rows = append(rows[:i], rows[i+1:]...)
				}
				return m.Sites.Rows.Save(rows)
			})
			if cleanupErr := finish(e == nil); cleanupErr != nil {
				return errors.Join(e, cleanupErr)
			}
			return e
		}
	}
	return site.ErrNotFound
}
