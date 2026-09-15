package audit

import (
	"bytes"
	"log"
	"nginx_web_ui/internal/store"
	"path/filepath"
	"strings"
	"testing"
)

func TestAudit(t *testing.T) {
	s := Service{store.New[Entry](filepath.Join(t.TempDir(), "audit.json"))}
	for _, a := range []string{"LOGIN", "CREATE_SITE", "NGINX_TEST"} {
		s.Record(Entry{Action: a, Success: true})
	}
	p, e := s.List(1, 2)
	if e != nil || p.Total != 3 || p.Items[0].Action != "NGINX_TEST" {
		t.Fatal(p, e)
	}
	p, e = s.List(2, 2)
	if e != nil || len(p.Items) != 1 {
		t.Fatal(p, e)
	}
	p, e = s.List(999999999, 100)
	if e != nil || len(p.Items) != 0 {
		t.Fatal(p, e)
	}
	var b bytes.Buffer
	old := log.Writer()
	log.SetOutput(&b)
	defer log.SetOutput(old)
	s.Rows = store.New[Entry](filepath.Join(t.TempDir(), "missing", "audit.json"))
	s.Record(Entry{Action: "CREATE_SITE"})
	if !strings.Contains(b.String(), "审计日志写入失败") {
		t.Fatal("未记录应用日志")
	}
}
