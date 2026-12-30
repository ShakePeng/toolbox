package store

import (
	"fmt"
	"github.com/ShakePeng/toolbox/sdk"
	"net/http"
	"net/http/httptest"
	"testing"
)

type detailTransport struct{ server string }

func (t detailTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	local, err := http.NewRequestWithContext(req.Context(), "GET", t.server+req.URL.Path, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultTransport.RoundTrip(local)
}
func TestDetailsCache(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ShakePeng/toolbox-plugins/main/store/details/demo.json" {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `{"id":"demo","description":"示例","versions":[{"version":"1.0.0","releaseNotes":"首版"}]}`)
	}))
	defer server.Close()
	m := Manager{Dir: t.TempDir(), Client: &http.Client{Transport: detailTransport{server.URL}}}
	item := Plugin{Manifest: sdk.Manifest{ID: "demo", Name: "示例", Keyword: "demo", APIVersion: sdk.APIVersion}, Version: "1.0.0"}
	if _, err := m.Details(t.Context(), item); err != nil {
		t.Fatal(err)
	}
	server.Close()
	if d, err := m.Details(t.Context(), item); err != nil || len(d.Versions) != 1 {
		t.Fatal(err, d)
	}
	item.Version = "1.1.0"
	if d, err := m.Details(t.Context(), item); err == nil || len(d.Versions) != 1 {
		t.Fatal("断网未保留历史")
	}
}
