package store

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// JSON 文件只允许一个服务进程写入；退出时内核自动释放文件锁。
func LockDir(dir string) (*os.File, error) {
	f, e := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, fmt.Errorf("数据目录已被另一进程使用: %w", e)
	}
	return f, nil
}
