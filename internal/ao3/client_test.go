package ao3

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestClientTwoPhaseAndRetry(t *testing.T) {
	ch1HTML, err := os.ReadFile("testdata/multichapter_ch1.html")
	if err != nil {
		t.Fatal(err)
	}
	fullHTML, err := os.ReadFile("testdata/multichapter_full.html")
	if err != nil {
		t.Fatal(err)
	}
	navHTML, err := os.ReadFile("testdata/navigate.html")
	if err != nil {
		t.Fatal(err)
	}
	pngBytes := makeTinyPNG(t)

	// Inject an inline image into chapter 2 in the mock full HTML.
	var firstHit atomic.Int32
	var reqCount atomic.Int32
	var imgHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		switch {
		case r.URL.Path == "/works/12345678" && r.URL.Query().Get("view_full_work") == "true":
			withImg := strings.Replace(
				string(fullHTML),
				"UNIQUE_CH2_TEXT:",
				`<img src="/img/panel.png" alt="Star Map"/> UNIQUE_CH2_TEXT:`,
				1,
			)
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(withImg))
		case r.URL.Path == "/works/12345678":
			if firstHit.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte("The bot servers are currently overloaded"))
				return
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(ch1HTML)
		case r.URL.Path == "/works/12345678/navigate":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(navHTML)
		case r.URL.Path == "/img/panel.png":
			imgHits.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient(ClientOptions{
		BaseURL: srv.URL,
		Delay:   1 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	work, cached, err := client.FetchInitialWork(ctx, "12345678", nil)
	if err != nil {
		t.Fatalf("FetchInitialWork failed: %v", err)
	}
	if len(work.ChapterIndex) != 4 || work.ChapterIndex[1].Title != "Orbit Around Kepler" {
		t.Fatalf("expected navigate titles to merge, got %+v", work.ChapterIndex)
	}

	// Request all 4 chapters with images enabled -> should trigger single view_full_work fetch + 1 image fetch.
	if err := client.LoadSelectedChapters(ctx, work, cached, []int{1, 2, 3, 4}, true, nil); err != nil {
		t.Fatalf("LoadSelectedChapters failed: %v", err)
	}
	if len(work.Chapters) != 4 {
		t.Fatalf("expected 4 chapters, got %d", len(work.Chapters))
	}
	if len(work.Images) != 1 || imgHits.Load() != 1 {
		t.Fatalf("expected 1 embedded image and 1 image hit, got %d images / %d hits", len(work.Images), imgHits.Load())
	}
	if !strings.Contains(work.Chapters[1].ContentHTML, `src="images/img_001.png"`) {
		t.Errorf("expected rewritten image src in chapter 2: %s", work.Chapters[1].ContentHTML)
	}
	if !strings.Contains(work.EndNotesHTML, "Work endnote:") {
		t.Errorf("expected work endnotes merged from full work fetch")
	}

	// Verify Retry happened and total requests stayed low: 1 (429) + 1 (ch1) + 1 (nav) + 1 (full) + 1 (img) = 5.
	if got := reqCount.Load(); got != 5 {
		t.Errorf("expected 5 total HTTP requests, got %d", got)
	}
}

func TestClientPartialSelectionSkipsImages(t *testing.T) {
	fullHTML, err := os.ReadFile("testdata/multichapter_full.html")
	if err != nil {
		t.Fatal(err)
	}
	ch2HTML := strings.Replace(
		string(fullHTML),
		"UNIQUE_CH2_TEXT:",
		`<img src="https://example.invalid/never.png" alt="Should Strip"/> UNIQUE_CH2_TEXT:`,
		1,
	)

	work, cached, err := ParseWorkPage(strings.NewReader(ch2HTML), "12345678")
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(ClientOptions{Delay: 1 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}

	if err := client.LoadSelectedChapters(context.Background(), work, cached, []int{2}, false, nil); err != nil {
		t.Fatal(err)
	}
	if len(work.Chapters) != 1 || work.Chapters[0].Number != 2 {
		t.Fatalf("expected only chapter 2, got %+v", work.Chapters)
	}
	if len(work.Images) != 0 {
		t.Errorf("expected 0 images when includeImages=false")
	}
	if strings.Contains(work.Chapters[0].ContentHTML, "<img") {
		t.Errorf("expected img tag stripped when includeImages=false: %s", work.Chapters[0].ContentHTML)
	}
}

func TestClientHTTPSFallbackToHTTP(t *testing.T) {
	oneshotHTML, err := os.ReadFile("testdata/oneshot.html")
	if err != nil {
		t.Fatal(err)
	}
	pngBytes := makeTinyPNG(t)

	var sawViewAdultCookie atomic.Bool
	var imgHits atomic.Int32
	var srvURL string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/works/12345678":
			if c, err := r.Cookie("view_adult"); err == nil && c.Value == "true" {
				sawViewAdultCookie.Store(true)
			}
			httpsImgURL := strings.Replace(srvURL, "http://", "https://", 1) + "/img/fallback.png"
			withImg := strings.Replace(
				string(oneshotHTML),
				"She poured the tea.",
				`<img src="`+httpsImgURL+`" alt="Teacup"/> She poured the tea.`,
				1,
			)
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(withImg))
		case "/img/fallback.png":
			imgHits.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	httpsBase := strings.Replace(srv.URL, "http://", "https://", 1)
	client, err := NewClient(ClientOptions{
		BaseURL: httpsBase,
		Delay:   1 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	var logs []string
	logFn := func(msg string) {
		logs = append(logs, msg)
	}

	ctx := context.Background()
	work, cached, err := client.FetchInitialWork(ctx, "12345678", logFn)
	if err != nil {
		t.Fatalf("FetchInitialWork with HTTPS->HTTP fallback failed: %v", err)
	}
	if !sawViewAdultCookie.Load() {
		t.Errorf("expected view_adult=true cookie to be sent on HTTP fallback request")
	}
	if client.BaseURL != srv.URL {
		t.Errorf("expected client.BaseURL to downgrade to %q, got %q", srv.URL, client.BaseURL)
	}
	if err := client.LoadSelectedChapters(ctx, work, cached, []int{1}, true, logFn); err != nil {
		t.Fatalf("LoadSelectedChapters failed: %v", err)
	}
	if len(work.Images) != 1 || imgHits.Load() != 1 {
		t.Fatalf("expected 1 fallback-fetched image, got %d images / %d hits", len(work.Images), imgHits.Load())
	}
	if !strings.Contains(work.Chapters[0].ContentHTML, `src="images/img_001.png"`) {
		t.Errorf("expected rewritten image src in chapter 1: %s", work.Chapters[0].ContentHTML)
	}
	var fallbackLogs int
	for _, msg := range logs {
		if strings.Contains(msg, "falling back to HTTP") {
			fallbackLogs++
		}
	}
	if fallbackLogs < 2 {
		t.Errorf("expected at least 2 fallback log messages (work + image), got %d: %v", fallbackLogs, logs)
	}
}

func TestClientDownloadEndpointSingleRequest(t *testing.T) {
	dlHTML := `<!DOCTYPE html>
<html lang="en"><body>
<div id="preface"><div class="meta">
  <dl class="tags"><dt>Language:</dt><dd>English</dd><dt>Stats:</dt><dd>Words: 300 Chapters: 3/3</dd></dl>
  <h1>Cached Work</h1>
  <div class="byline">by <a rel="author" href="#">CacheAuthor</a></div>
</div></div>
<div id="chapters" class="userstuff">
  <div class="meta group"><h2 class="heading">Chapter 1: One</h2></div>
  <div class="userstuff"><p>First.</p></div>
  <div class="meta group"><h2 class="heading">Chapter 2: Two</h2></div>
  <div class="userstuff"><p>Second.</p></div>
  <div class="meta group"><h2 class="heading">Chapter 3: Three</h2></div>
  <div class="userstuff"><p>Third.</p></div>
</div>
</body></html>`

	var dlHits, workHits atomic.Int32
	dlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/downloads/12345678/work.html" {
			dlHits.Add(1)
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(dlHTML))
			return
		}
		http.NotFound(w, r)
	}))
	defer dlSrv.Close()

	workSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workHits.Add(1)
		http.Error(w, "should not hit /works/", http.StatusTooManyRequests)
	}))
	defer workSrv.Close()

	client, err := NewClient(ClientOptions{
		BaseURL:         workSrv.URL,
		DownloadBaseURL: dlSrv.URL,
		Delay:           1 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	work, cached, err := client.FetchInitialWork(ctx, "12345678", nil)
	if err != nil {
		t.Fatalf("FetchInitialWork failed: %v", err)
	}
	if err := client.LoadSelectedChapters(ctx, work, cached, []int{1, 3}, false, nil); err != nil {
		t.Fatalf("LoadSelectedChapters failed: %v", err)
	}
	if dlHits.Load() != 1 || workHits.Load() != 0 {
		t.Fatalf("expected 1 download hit and 0 work hits, got dl=%d work=%d", dlHits.Load(), workHits.Load())
	}
	if len(work.Chapters) != 2 || work.Chapters[0].Number != 1 || work.Chapters[1].Number != 3 {
		t.Fatalf("unexpected selected chapters: %+v", work.Chapters)
	}
}

func TestClientTimeoutDoesNotFallbackToHTTP(t *testing.T) {
	var httpHits atomic.Int32
	slowHTTPS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpHits.Add(1)
		select {
		case <-time.After(500 * time.Millisecond):
		case <-r.Context().Done():
		}
	}))
	defer slowHTTPS.Close()

	hc := slowHTTPS.Client()
	tr := hc.Transport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 50 * time.Millisecond
	hc.Transport = tr

	client, err := NewClient(ClientOptions{
		BaseURL:    slowHTTPS.URL,
		HTTPClient: hc,
		Delay:      1 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	var logs []string
	_, _, err = client.FetchInitialWork(context.Background(), "12345678", func(msg string) {
		logs = append(logs, msg)
	})
	if err == nil {
		t.Fatalf("expected timeout error, got nil")
	}
	if httpHits.Load() != 1 {
		t.Errorf("expected exactly 1 HTTPS attempt and 0 HTTP fallback attempts, got %d hits", httpHits.Load())
	}
	for _, msg := range logs {
		if strings.Contains(msg, "falling back to HTTP") {
			t.Errorf("should not fall back to HTTP on timeout, got log: %s", msg)
		}
	}
}
