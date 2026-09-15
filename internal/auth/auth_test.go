package auth

import (
	"encoding/json"
	"nginx_web_ui/internal/store"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuth(t *testing.T) {
	s := New(store.New[User](filepath.Join(t.TempDir(), "users.json")), time.Hour)
	u, e := s.Create("admin", "password123", true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Create("admin", "password123", true); e == nil {
		t.Fatal("重复初始化")
	}
	if _, e = s.Create("admin", "password123", false); e == nil {
		t.Fatal("重复用户名")
	}
	if _, _, e = s.Login("admin", "incorrect"); e == nil {
		t.Fatal("错误密码")
	}
	token, _, e := s.Login("admin", "password123")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Resolve(token); e != nil {
		t.Fatal(e)
	}
	if e = s.Delete(u.ID); e == nil {
		t.Fatal("删除最后用户")
	}
	b, _ := json.Marshal(u)
	if strings.Contains(string(b), "hash") {
		t.Fatal("泄漏哈希")
	}
	now := s.now()
	s.now = func() time.Time { return now.Add(2 * time.Hour) }
	if _, e = s.Resolve(token); e == nil {
		t.Fatal("会话未过期")
	}
	s.now = time.Now
	token, _, _ = s.Login("admin", "password123")
	if e = s.ChangePassword(u.ID, "wrong", "password456", true); e == nil {
		t.Fatal("原密码错误")
	}
	if e = s.ChangePassword(u.ID, "password123", "password456", true); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Resolve(token); e == nil {
		t.Fatal("改密未撤销会话")
	}
	v, e := s.Create("second", "password123", false)
	if e != nil {
		t.Fatal(e)
	}
	token, _, _ = s.Login("second", "password123")
	if e = s.Delete(v.ID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Resolve(token); e == nil {
		t.Fatal("删用户未撤销会话")
	}
}

func TestConcurrentInit(t *testing.T) {
	s := New(store.New[User](filepath.Join(t.TempDir(), "users.json")), time.Hour)
	ch := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() { _, e := s.Create("admin", "password123", true); ch <- e }()
	}
	success := 0
	for i := 0; i < 4; i++ {
		if <-ch == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatal("初始化并发保护失败", success)
	}
}
