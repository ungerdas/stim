package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestUIBuild(t *testing.T) {
	ui := fstest.MapFS{"index.html": {Data: []byte(`<script type="module" crossorigin src="/assets/index-Cn5t_lV-1u.js"></script>`)}}
	if got := uiBuild(ui); got != "index-Cn5t_lV-1u.js" {
		t.Errorf("uiBuild = %q", got)
	}
	if got := uiBuild(fstest.MapFS{}); got != "" {
		t.Errorf("without a built UI, uiBuild = %q", got)
	}
}

func TestStampMarksAPIAnswers(t *testing.T) {
	h := stamp(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), "index-x.js")
	for path, want := range map[string]string{"/api/torrents": "index-x.js", "/": "", "/assets/index-x.js": ""} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if got := rec.Header().Get("X-Stim-UI"); got != want {
			t.Errorf("%s: X-Stim-UI = %q, want %q", path, got, want)
		}
	}
}
