package nginx

import (
	"context"
	"nginx_web_ui/internal/config"
	"nginx_web_ui/internal/site"
	"nginx_web_ui/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct {
	failAt int
	calls  []string
}

func (f *fakeRunner) Run(_ context.Context, c string) Result {
	f.calls = append(f.calls, c)
	r := Result{Command: c}
	if len(f.calls) == f.failAt {
		r.ExitCode = 1
		r.Stderr = "mock failure"
	}
	return r
}
func manager(t *testing.T) (*Manager, *fakeRunner) {
	t.Helper()
	c := config.Config{}
	c.Nginx.ConfigDir = t.TempDir()
	c.Storage.WWWRoot = t.TempDir()
	c.Nginx.AutoReload = true
	c.Nginx.TestCommand = "test"
	c.Nginx.ReloadCommand = "reload"
	c.Nginx.RestartCommand = "restart"
	c.Nginx.TimeoutSeconds = 1
	f := &fakeRunner{}
	return New(c, site.New(store.New[site.Site](filepath.Join(t.TempDir(), "sites.json"))), f), f
}
func input() site.Input {
	return site.Input{Name: "test", PrimaryDomain: "example.com", Type: "redirect", RedirectURL: "https://target.com/a?x=1&y=2", Enabled: true}
}
func TestTransactions(t *testing.T) {
	for _, fail := range []int{0, 1, 2} {
		t.Run(string(rune('0'+fail)), func(t *testing.T) {
			m, f := manager(t)
			v, e := m.Save(context.Background(), "", input())
			if e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(m.Config.Nginx.ConfigDir, "example.com.conf")
			before, _ := os.ReadFile(path)
			f.calls = nil
			f.failAt = fail
			in := input()
			in.RedirectURL = "https://changed.com"
			_, e = m.Save(context.Background(), v.ID, in)
			after, _ := os.ReadFile(path)
			if fail > 0 {
				if e == nil || string(before) != string(after) {
					t.Fatal("未恢复", e)
				}
				saved, _ := m.Sites.Get(v.ID)
				if saved.RedirectURL != input().RedirectURL {
					t.Fatal("DB 未恢复")
				}
			} else if e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestOwnershipAndDisable(t *testing.T) {
	m, f := manager(t)
	path := filepath.Join(m.Config.Nginx.ConfigDir, "example.com.conf")
	if e := os.WriteFile(path, []byte("external"), 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := m.Save(context.Background(), "", input()); e == nil {
		t.Fatal("覆盖未管理配置")
	}
	os.Remove(path)
	v, e := m.Save(context.Background(), "", input())
	if e != nil {
		t.Fatal(e)
	}
	if _, e = m.Enable(context.Background(), v.ID, false); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(path + ".disabled"); e != nil {
		t.Fatal(e)
	}
	if e = m.Delete(context.Background(), v.ID); e != nil {
		t.Fatal(e)
	}
	m.Config.Nginx.AutoReload = false
	f.calls = nil
	if _, e = m.Save(context.Background(), "", input()); e != nil {
		t.Fatal(e)
	}
	if len(f.calls) != 0 {
		t.Fatal("手动模式执行了命令")
	}
}
func TestGenerateAndRunner(t *testing.T) {
	v, _ := site.Prepare(nil, "", input())
	b, e := Generate(v, "/data/root")
	if e != nil || !strings.Contains(string(b), "return 302") || strings.Contains(string(b), "request_uri") {
		t.Fatal(string(b), e)
	}
	v.Type = "static"
	b, e = Generate(v, "/data/root")
	if e != nil || !strings.Contains(string(b), "try_files $uri $uri/ =404;") {
		t.Fatal(string(b), e)
	}
	r := CommandRunner{}.Run(context.Background(), "/usr/bin/true")
	if r.ExitCode != 0 {
		t.Fatal(r)
	}
	r = CommandRunner{}.Run(context.Background(), "/usr/bin/false")
	if r.ExitCode == 0 {
		t.Fatal(r)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	r = CommandRunner{}.Run(ctx, "/bin/sleep 2")
	if r.ExitCode == 0 || r.Duration > 1000 {
		t.Fatal(r)
	}
	r = CommandRunner{}.Run(context.Background(), "echo x; touch /tmp/no")
	if r.ExitCode == 0 {
		t.Fatal(r)
	}
}
func TestFileFailureAndDBFailure(t *testing.T) {
	m, _ := manager(t)
	v, e := m.Save(context.Background(), "", input())
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(m.Config.Nginx.ConfigDir, "example.com.conf")
	before, _ := os.ReadFile(p)
	if e = os.Mkdir(p+".disabled", 0700); e != nil {
		t.Fatal(e)
	}
	if _, e = m.Enable(context.Background(), v.ID, false); e == nil {
		t.Fatal("目录冒充配置")
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatal("旧配置改变")
	}
	os.Remove(p + ".disabled")
	m.mu.Lock()
	e = m.apply(context.Background(), &v, nil, func() error { return os.ErrPermission })
	m.mu.Unlock()
	if e == nil {
		t.Fatal("忽略提交错误")
	}
	after, _ = os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatal("DB 失败未恢复")
	}
}

func TestStaticDeleteRestoresFiles(t *testing.T) {
	m, f := manager(t)
	in := input()
	in.Type = "static"
	v, e := m.Save(context.Background(), "", in)
	if e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(m.Config.Storage.WWWRoot, v.PrimaryDomain)
	if e = os.Mkdir(root, 0755); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(root, "index.html")
	if e = os.WriteFile(file, []byte("previous"), 0644); e != nil {
		t.Fatal(e)
	}
	f.calls = nil
	f.failAt = 1
	if e = m.Delete(context.Background(), v.ID); e == nil {
		t.Fatal("检测失败却删除")
	}
	b, e := os.ReadFile(file)
	if e != nil || string(b) != "previous" {
		t.Fatal("未恢复静态文件", e)
	}
	if _, e = m.Sites.Get(v.ID); e != nil {
		t.Fatal(e)
	}
	f.calls = nil
	f.failAt = 0
	if e = m.Delete(context.Background(), v.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("未删除目录", e)
	}
}

func TestConcurrentDomainCreation(t *testing.T) {
	m, _ := manager(t)
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() { _, e := m.Save(context.Background(), "", input()); results <- e }()
	}
	success := 0
	for i := 0; i < 8; i++ {
		if <-results == nil {
			success++
		}
	}
	rows, e := m.Sites.List()
	if e != nil || success != 1 || len(rows) != 1 {
		t.Fatal("并发域名重复", success, len(rows), e)
	}
}

func TestRollbackFailureIsVisible(t *testing.T) {
	m, f := manager(t)
	v, e := m.Save(context.Background(), "", input())
	if e != nil {
		t.Fatal(e)
	}
	f.failAt = 0
	m.mu.Lock()
	e = m.apply(context.Background(), &v, nil, func() error {
		p := filepath.Join(m.Config.Nginx.ConfigDir, "example.com.conf")
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
		return os.ErrPermission
	})
	m.mu.Unlock()
	if e == nil || !strings.Contains(e.Error(), "恢复失败") {
		t.Fatal(e)
	}
}

func TestTypeChangeAndUnmanagedRoot(t *testing.T) {
	m, f := manager(t)
	root := filepath.Join(m.Config.Storage.WWWRoot, "example.com")
	if e := os.Mkdir(root, 0755); e != nil {
		t.Fatal(e)
	}
	in := input()
	in.Type = "static"
	if _, e := m.Save(context.Background(), "", in); e == nil {
		t.Fatal("接管外部目录")
	}
	if e := os.Remove(root); e != nil {
		t.Fatal(e)
	}
	v, e := m.Save(context.Background(), "", in)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(root, 0755); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, "index.html"), []byte("old"), 0644); e != nil {
		t.Fatal(e)
	}
	f.calls = nil
	f.failAt = 1
	if _, e = m.Save(context.Background(), v.ID, input()); e == nil {
		t.Fatal("应检测失败")
	}
	if _, e = os.Stat(filepath.Join(root, "index.html")); e != nil {
		t.Fatal("转换失败未恢复文件", e)
	}
	f.calls = nil
	f.failAt = 0
	if _, e = m.Save(context.Background(), v.ID, input()); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(root); !os.IsNotExist(e) {
		t.Fatal("转换成功未清理文件", e)
	}
	if _, e = m.Save(context.Background(), v.ID, in); e != nil {
		t.Fatal(e)
	}
}

func TestLocalModeSkipsAllCommands(t *testing.T) {
	m, runner := manager(t)
	m.Config.LocalMode = true
	ctx := context.Background()
	v, err := m.Save(ctx, "", input())
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"test", "reload", "restart"} {
		result, err := m.Command(ctx, action)
		if err != nil || !result.Skipped || result.Stdout == "" {
			t.Fatalf("%s: %+v %v", action, result, err)
		}
	}
	if err = m.Delete(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 0 {
		t.Fatal("本地模式执行了真实命令", runner.calls)
	}
	status, err := m.Status()
	if err != nil || status["local_mode"] != true {
		t.Fatal(status, err)
	}
	m.Config.LocalMode = false
	if _, err = m.Command(ctx, "test"); err != nil || len(runner.calls) != 1 {
		t.Fatal("非本地模式未执行命令", err)
	}
}
