package pypi

import (
	"fmt"
	"github.com/ossf/package-feeds/pkg/feeds"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePyPI answers the XML-RPC methods the artifact feed may call. PyPI rejects the old
// `changelog` method with a fault, so the fake does the same.
type fakePyPI struct {
	mu      sync.Mutex
	methods []string
	sinces  []string
}

func (f *fakePyPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	text := string(body)

	method := ""
	if i := strings.Index(text, "<methodName>"); i >= 0 {
		rest := text[i+len("<methodName>"):]
		method = rest[:strings.Index(rest, "</methodName>")]
	}

	f.mu.Lock()
	f.methods = append(f.methods, method)
	f.mu.Unlock()

	w.Header().Set("Content-Type", "text/xml")
	switch method {
	case "changelog_last_serial":
		fmt.Fprint(w, `<?xml version='1.0'?><methodResponse><params><param><value><int>1000</int></value></param></params></methodResponse>`)
	case "changelog_since_serial":
		since := ""
		if i := strings.Index(text, "<int>"); i >= 0 {
			rest := text[i+len("<int>"):]
			since = rest[:strings.Index(rest, "</int>")]
		}
		f.mu.Lock()
		f.sinces = append(f.sinces, since)
		f.mu.Unlock()
		if len(f.sinces) > 1 {
			fmt.Fprint(w, `<?xml version='1.0'?><methodResponse><params><param><value><array><data></data></array></value></param></params></methodResponse>`)
			return
		}
		now := time.Now().Unix()
		fmt.Fprintf(w, `<?xml version='1.0'?><methodResponse><params><param><value><array><data>
<value><array><data><value><string>demo</string></value><value><string>1.0</string></value><value><int>%d</int></value><value><string>new release</string></value><value><int>990</int></value></data></array></value>
<value><array><data><value><string>demo</string></value><value><string>1.0</string></value><value><int>%d</int></value><value><string>add py3 file demo-1.0-py3-none-any.whl</string></value><value><int>991</int></value></data></array></value>
</data></array></value></param></params></methodResponse>`, now, now)
	default:
		fmt.Fprint(w, `<?xml version='1.0'?><methodResponse><fault><value><struct><member><name>faultCode</name><value><int>-32500</int></value></member><member><name>faultString</name><value><string>ValueError: The changelog method has been deprecated, use changelog_since_serial instead.</string></value></member></struct></value></fault></methodResponse>`)
	}
}

func TestArtifactFeedUsesChangelogSinceSerial(t *testing.T) {
	t.Parallel()

	fake := &fakePyPI{}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	feed, err := NewArtifactFeed(feedOptionsForTest())
	if err != nil {
		t.Fatal(err)
	}
	feed.baseURL = srv.URL

	pkgs, _, errs := feed.Latest(time.Now().Add(-time.Hour))
	if len(errs) != 0 {
		t.Fatalf("Latest returned errors: %v", errs)
	}
	if len(pkgs) != 1 || pkgs[0].ArtifactID != "demo-1.0-py3-none-any.whl" {
		t.Fatalf("expected the one uploaded artifact, got %v", pkgs)
	}

	// The next run must continue after the last serial seen (991), not start over.
	if _, _, errs = feed.Latest(time.Now().Add(-time.Hour)); len(errs) != 0 {
		t.Fatalf("second Latest returned errors: %v", errs)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.sinces) != 2 || fake.sinces[1] != "991" {
		t.Errorf("expected second call to ask for changes since serial 991, got %v", fake.sinces)
	}
}

func feedOptionsForTest() feeds.FeedOptions { return feeds.FeedOptions{} }
