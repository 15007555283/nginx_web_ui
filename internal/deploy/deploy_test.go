package deploy

import (
	"archive/zip"
	"bytes"
	"context"
	"nginx_web_ui/internal/config"
	"os"
	"path/filepath"
	"testing"
)

func archive(t *testing.T, names []string, mode os.FileMode) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range names {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(mode)
		f, e := z.CreateHeader(h)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.Write([]byte("hello")); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestUnsafeArchives(t *testing.T) {
	for _, tc := range []struct {
		name  string
		data  []byte
		files int
		size  int64
		ok    bool
	}{{"normal", archive(t, []string{"dist/index.html"}, 0644), 10, 100, true}, {"broken", []byte("broken"), 10, 100, false}, {"empty", archive(t, nil, 0644), 10, 100, false}, {"traversal", archive(t, []string{"../outside"}, 0644), 10, 100, false}, {"absolute", archive(t, []string{"/outside"}, 0644), 10, 100, false}, {"windows", archive(t, []string{"C:\\outside"}, 0644), 10, 100, false}, {"symlink", archive(t, []string{"link"}, os.ModeSymlink|0777), 10, 100, false}, {"special", archive(t, []string{"pipe"}, os.ModeNamedPipe|0644), 10, 100, false}, {"files", archive(t, []string{"a", "b"}, 0644), 1, 100, false}, {"size", archive(t, []string{"a"}, 0644), 10, 2, false}, {"duplicate", archive(t, []string{"a", "a"}, 0644), 10, 100, false}} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "a.zip")
			if e := os.WriteFile(p, tc.data, 0600); e != nil {
				t.Fatal(e)
			}
			e := Extract(context.Background(), p, t.TempDir(), tc.files, tc.size)
			if (e == nil) != tc.ok {
				t.Fatal(e)
			}
		})
	}
}
func TestUploadReplacement(t *testing.T) {
	c := config.Config{}
	c.Storage.UploadDir = t.TempDir()
	c.Storage.TmpDir = t.TempDir()
	c.Storage.WWWRoot = t.TempDir()
	c.Upload.MaxSizeMB = 1
	c.Upload.MaxExpandedMB = 1
	c.Upload.MaxFiles = 10
	d := Deployer{c}
	root := filepath.Join(c.Storage.WWWRoot, "example.com")
	if e := os.Mkdir(root, 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "old.txt"), []byte("old"), 0644); e != nil {
		t.Fatal(e)
	}
	if e := d.Upload(context.Background(), "example.com", bytes.NewReader([]byte("bad"))); e == nil {
		t.Fatal("损坏包")
	}
	if _, e := os.Stat(filepath.Join(root, "old.txt")); e != nil {
		t.Fatal("旧站点被删除")
	}
	if e := d.Upload(context.Background(), "example.com", bytes.NewReader(archive(t, []string{"dist/new.txt"}, 0644))); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(root, "old.txt")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(root, "dist/new.txt")); e != nil {
		t.Fatal("ZIP 层级被改变", e)
	}
	finish, e := StageDelete(c.Storage.WWWRoot, "example.com")
	if e != nil {
		t.Fatal(e)
	}
	if e = finish(false); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(root); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{c.Storage.UploadDir, c.Storage.TmpDir} {
		entries, _ := os.ReadDir(p)
		if len(entries) != 0 {
			t.Fatal("残留临时文件")
		}
	}
}

func TestUploadLimitsSymlinkAndCancellation(t *testing.T) {
	c := config.Config{}
	c.Storage.UploadDir = t.TempDir()
	c.Storage.TmpDir = t.TempDir()
	c.Storage.WWWRoot = t.TempDir()
	c.Upload.MaxSizeMB = 1
	c.Upload.MaxExpandedMB = 1
	c.Upload.MaxFiles = 10
	d := Deployer{c}
	if e := d.Upload(context.Background(), "example.com", bytes.NewReader(make([]byte, (1<<20)+1))); e == nil {
		t.Fatal("上传限额无效")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := d.Upload(ctx, "example.com", bytes.NewReader(archive(t, []string{"a"}, 0644))); e == nil {
		t.Fatal("忽略取消")
	}
	external := t.TempDir()
	if e := os.Symlink(external, filepath.Join(c.Storage.WWWRoot, "example.com")); e != nil {
		t.Fatal(e)
	}
	if e := d.Upload(context.Background(), "example.com", bytes.NewReader(archive(t, []string{"a"}, 0644))); e == nil {
		t.Fatal("覆盖符号链接")
	}
	entries, e := os.ReadDir(external)
	if e != nil || len(entries) != 0 {
		t.Fatal("修改了外部目录")
	}
}
