package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// Store 由应用启动时统一创建；同一文件的所有操作共享锁。
type Store[T any] struct {
	mu   sync.Mutex
	path string
}

func New[T any](path string) *Store[T] { return &Store[T]{path: path} }
func (s *Store[T]) load() ([]T, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return []T{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return []T{}, nil
	}
	var rows []T
	if err = json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("JSON 文件损坏 %s: %w", s.path, err)
	}
	if rows == nil {
		rows = []T{}
	}
	return rows, nil
}
func (s *Store[T]) Load() ([]T, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.load() }
func (s *Store[T]) Save(rows []T) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.load(); err != nil {
		return err
	}
	return s.save(rows)
}
func (s *Store[T]) Update(fn func([]T) ([]T, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.load()
	if err != nil {
		return err
	}
	rows, err = fn(rows)
	if err != nil {
		return err
	}
	return s.save(rows)
}
func (s *Store[T]) Delete(match func(T) bool) error {
	return s.Update(func(rows []T) ([]T, error) {
		out := make([]T, 0, len(rows))
		for _, r := range rows {
			if !match(r) {
				out = append(out, r)
			}
		}
		return out, nil
	})
}
func (s *Store[T]) save(rows []T) error {
	if rows == nil {
		rows = []T{}
	}
	b, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(s.path, b, 0600)
}
func AtomicWrite(path string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".write-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer func() {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("临时写入文件清理失败: %v", err)
		}
	}()
	if err = f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
