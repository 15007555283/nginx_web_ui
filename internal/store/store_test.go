package store

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStore(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.json")
	s := New[int](p)
	r, e := s.Load()
	if e != nil || len(r) != 0 {
		t.Fatal(r, e)
	}
	if e = s.Save([]int{1}); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := s.Update(func(r []int) ([]int, error) { return append(r, 1), nil }); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	r, e = s.Load()
	if e != nil || len(r) != 51 {
		t.Fatal(len(r), e)
	}
	if e = s.Update(func(r []int) ([]int, error) { return nil, errors.New("abort") }); e == nil {
		t.Fatal("回调错误")
	}
	if e = s.Delete(func(n int) bool { return n == 1 }); e != nil {
		t.Fatal(e)
	}
	r, _ = s.Load()
	if len(r) != 0 {
		t.Fatal(r)
	}
	for _, v := range []string{"", "  ", "null"} {
		if e = os.WriteFile(p, []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = s.Load(); e != nil {
			t.Fatal(e)
		}
	}
	if e = os.WriteFile(p, []byte("broken"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Load(); e == nil {
		t.Fatal("损坏未报错")
	}
	if e = s.Save([]int{1}); e == nil {
		t.Fatal("不应覆盖损坏文件")
	}
	b, _ := os.ReadFile(p)
	if string(b) != "broken" {
		t.Fatal("损坏文件被覆盖")
	}
}

func TestSingleWriter(t *testing.T) {
	dir := t.TempDir()
	f, e := LockDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	if second, e := LockDir(dir); e == nil {
		second.Close()
		t.Fatal("同一目录允许多进程锁")
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	f, e = LockDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	f.Close()
}
