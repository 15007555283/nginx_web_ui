package api

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHistoryFallback(t *testing.T) {
	r := New()
	files := fstest.MapFS{"index.html": {Data: []byte("<html>console</html>")}, "assets/app.js": {Data: []byte("console.log('ok')")}}
	if e := Frontend(r, files); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{{"/", 200, "<html>"}, {"/sites", 200, "<html>"}, {"/login", 200, "<html>"}, {"/assets/app.js", 200, "console.log"}, {"/assets/missing.js", 404, "NOT_FOUND"}, {"/api/missing", 404, "NOT_FOUND"}} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.body) {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}
