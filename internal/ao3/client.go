package ao3

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "golang.org/x/image/webp"

	"github.com/letkowsky/ao3-dl/internal/model"
)

const (
	DefaultDelay           = 1200 * time.Millisecond
	DefaultDownloadBaseURL = "https://download.archiveofourown.org"
	defaultUserAgent       = "ao3-dl/0.1 (+https://github.com/letkowsky/ao3-dl)"
	maxImageBytes          = 15 << 20 // 15 MiB
	maxHTTPRetries         = 2
	maxRetryAfterDelay     = 30 * time.Second
	imageFetchTimeout      = 15 * time.Second
)

// Client fetches AO3 works, chapters, and inline images politely.
type Client struct {
	BaseURL         string
	DownloadBaseURL string
	UserAgent       string
	Delay           time.Duration
	HTTPClient      *http.Client
	rawCookie       string
}

// ClientOptions configures a new AO3 HTTP client.
type ClientOptions struct {
	BaseURL         string
	DownloadBaseURL string
	UserAgent       string
	Delay           time.Duration
	Cookie          string
	HTTPClient      *http.Client
}

// NewClient constructs a polite AO3 Client pre-populated with view_adult=true.
func NewClient(opts ClientOptions) (*Client, error) {
	baseURL := strings.TrimRight(opts.BaseURL, "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	parsedBase, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL %q: %w", baseURL, err)
	}

	ua := opts.UserAgent
	if ua == "" {
		ua = defaultUserAgent
	}

	delay := opts.Delay
	if delay == 0 {
		delay = DefaultDelay
	}
	if delay < 0 {
		delay = 0
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}

	// Pre-set view_adult=true so Mature/Explicit works bypass the confirmation screen.
	cookies := []*http.Cookie{
		{Name: "view_adult", Value: "true", Path: "/"},
	}
	if strings.TrimSpace(opts.Cookie) != "" {
		for _, part := range strings.Split(opts.Cookie, ";") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			k, v, ok := strings.Cut(part, "=")
			if ok && strings.TrimSpace(k) != "" {
				cookies = append(cookies, &http.Cookie{
					Name:  strings.TrimSpace(k),
					Value: strings.TrimSpace(v),
					Path:  "/",
				})
			}
		}
	}
	jar.SetCookies(parsedBase, cookies)

	downloadBaseURL := strings.TrimRight(opts.DownloadBaseURL, "/")
	if downloadBaseURL == "" && opts.BaseURL == "" {
		downloadBaseURL = DefaultDownloadBaseURL
	}
	if downloadBaseURL != "" {
		if parsedDL, dlErr := url.Parse(downloadBaseURL); dlErr == nil {
			jar.SetCookies(parsedDL, cookies)
		}
	}

	hc := opts.HTTPClient
	if hc == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.DialContext = (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext
		tr.TLSHandshakeTimeout = 15 * time.Second
		tr.ResponseHeaderTimeout = 45 * time.Second
		hc = &http.Client{
			Timeout:   90 * time.Second,
			Jar:       jar,
			Transport: tr,
		}
	} else if hc.Jar == nil {
		copied := *hc
		copied.Jar = jar
		hc = &copied
	}

	return &Client{
		BaseURL:         baseURL,
		DownloadBaseURL: downloadBaseURL,
		UserAgent:       ua,
		Delay:           delay,
		HTTPClient:      hc,
		rawCookie:       opts.Cookie,
	}, nil
}

// FetchInitialWork downloads work metadata and the chapter index, caching Chapter 1
// (or the entire work when served from AO3's nginx-cached download tier).
func (c *Client) FetchInitialWork(ctx context.Context, workID string, logFn func(string)) (*model.Work, map[int]model.Chapter, error) {
	// Prefer AO3's nginx-cached static download tier first: 1 fast cached request
	// gives full metadata and all chapters without hitting AO3's Rails bot queue.
	if c.DownloadBaseURL != "" {
		dlURL := fmt.Sprintf("%s/downloads/%s/work.html", c.DownloadBaseURL, workID)
		body, err := c.getWithRetry(ctx, dlURL, logFn)
		if errors.Is(err, ErrWorkNotFound) {
			return nil, nil, ErrWorkNotFound
		}
		if err == nil {
			work, cached, parseErr := ParseWorkPage(bytes.NewReader(body), workID)
			if parseErr == nil && len(cached) > 0 {
				work.URL = fmt.Sprintf("%s/works/%s", DefaultBaseURL, workID)
				return work, cached, nil
			}
			if logFn != nil {
				logFn(fmt.Sprintf("Note: cached download HTML unavailable (%v); falling back to /works/%s...", parseErr, workID))
			}
		} else if logFn != nil {
			logFn(fmt.Sprintf("Note: download endpoint unavailable (%v); falling back to /works/%s...", err, workID))
		}
	}

	initialURL := fmt.Sprintf("%s/works/%s?view_adult=true", c.BaseURL, workID)
	body, err := c.getWithRetry(ctx, initialURL, logFn)
	if err != nil {
		return nil, nil, err
	}

	work, cached, err := ParseWorkPage(bytes.NewReader(body), workID)
	if err != nil {
		return nil, nil, err
	}
	work.URL = fmt.Sprintf("%s/works/%s", DefaultBaseURL, workID)

	isMulti := len(work.ChapterIndex) > 1 || PostedChapterCount(work.Stats) > 1
	if isMulti && len(cached) < len(work.ChapterIndex) {
		if err := sleepCtx(ctx, c.Delay); err != nil {
			return nil, nil, err
		}
		navURL := fmt.Sprintf("%s/works/%s/navigate", c.BaseURL, workID)
		navBody, navErr := c.getWithRetry(ctx, navURL, logFn)
		if navErr == nil {
			if navIdx, parseErr := ParseNavigatePage(bytes.NewReader(navBody)); parseErr == nil && len(navIdx) > 0 {
				work.ChapterIndex = navIdx
			}
		} else if logFn != nil {
			logFn(fmt.Sprintf("Warning: could not fetch chapter index (%v); using abbreviated titles.", navErr))
		}
	}

	return work, cached, nil
}

// LoadSelectedChapters ensures all selected chapter numbers are loaded, sanitizes
// all HTML fragments into strict XHTML, and optionally downloads & embeds inline images.
func (c *Client) LoadSelectedChapters(
	ctx context.Context,
	work *model.Work,
	cached map[int]model.Chapter,
	selectedNums []int,
	includeImages bool,
	logFn func(string),
) error {
	if cached == nil {
		cached = make(map[int]model.Chapter)
	}

	var missing []int
	for _, n := range selectedNums {
		if _, ok := cached[n]; !ok {
			missing = append(missing, n)
		}
	}

	totalKnown := work.TotalChapters()
	if len(missing) > 0 {
		// Optimize network requests: fetch the full work once if 4+ chapters are missing
		// or the user requested the entire multi-chapter work.
		useFullWork := len(missing) >= 4 || (totalKnown > 1 && len(selectedNums) == totalKnown)
		if useFullWork {
			if logFn != nil {
				logFn("Fetching full work in a single request...")
			}
			fullURL := fmt.Sprintf("%s/works/%s?view_full_work=true&view_adult=true", c.BaseURL, work.ID)
			body, err := c.getWithRetry(ctx, fullURL, logFn)
			if err != nil {
				return err
			}
			fullWork, fullChaps, err := ParseWorkPage(bytes.NewReader(body), work.ID)
			if err != nil {
				return err
			}
			for n, ch := range fullChaps {
				cached[n] = ch
			}
			if fullWork.EndNotesHTML != "" {
				work.EndNotesHTML = fullWork.EndNotesHTML
			}
			if work.StartNotesHTML == "" && fullWork.StartNotesHTML != "" {
				work.StartNotesHTML = fullWork.StartNotesHTML
			}
		} else {
			metaByNum := make(map[int]model.ChapterMeta, len(work.ChapterIndex))
			for _, cm := range work.ChapterIndex {
				metaByNum[cm.Number] = cm
			}
			for i, n := range missing {
				if i > 0 {
					if err := sleepCtx(ctx, c.Delay); err != nil {
						return err
					}
				}
				cm, ok := metaByNum[n]
				if !ok || cm.ID == "" {
					// Fallback to full work if we lack a chapter ID.
					fullURL := fmt.Sprintf("%s/works/%s?view_full_work=true&view_adult=true", c.BaseURL, work.ID)
					body, err := c.getWithRetry(ctx, fullURL, logFn)
					if err != nil {
						return err
					}
					fullWork, fullChaps, err := ParseWorkPage(bytes.NewReader(body), work.ID)
					if err != nil {
						return err
					}
					for k, ch := range fullChaps {
						cached[k] = ch
					}
					if fullWork.EndNotesHTML != "" {
						work.EndNotesHTML = fullWork.EndNotesHTML
					}
					break
				}

				if logFn != nil {
					logFn(fmt.Sprintf("Fetching chapter %d/%d (%d of %d selected)...", n, totalKnown, i+1, len(missing)))
				}
				chURL := fmt.Sprintf("%s/works/%s/chapters/%s?view_adult=true", c.BaseURL, work.ID, cm.ID)
				body, err := c.getWithRetry(ctx, chURL, logFn)
				if err != nil {
					return err
				}
				chWork, chMap, err := ParseWorkPage(bytes.NewReader(body), work.ID)
				if err != nil {
					return err
				}
				if ch, found := chMap[n]; found {
					cached[n] = ch
				} else {
					for _, anyCh := range chMap {
						anyCh.Number = n
						cached[n] = anyCh
						break
					}
				}
				if chWork.EndNotesHTML != "" && work.EndNotesHTML == "" {
					work.EndNotesHTML = chWork.EndNotesHTML
				}
			}
		}
	}

	// Build selected chapter slice in ascending order.
	metaByNum := make(map[int]model.ChapterMeta, len(work.ChapterIndex))
	for _, cm := range work.ChapterIndex {
		metaByNum[cm.Number] = cm
	}

	selected := make([]model.Chapter, 0, len(selectedNums))
	for _, n := range selectedNums {
		ch, ok := cached[n]
		if !ok {
			return fmt.Errorf("chapter %d could not be retrieved from AO3", n)
		}
		if ch.Title == "" {
			if cm, exists := metaByNum[n]; exists && cm.Title != "" {
				ch.Title = cm.Title
			}
		}
		selected = append(selected, ch)
	}
	work.Chapters = selected

	// Fetch and embed images if requested; otherwise strip <img> tags cleanly.
	var resolveImg ImageResolver
	if includeImages {
		imgMap := make(map[string]*model.EmbeddedImage)
		baseRef, _ := url.Parse(c.BaseURL + "/")
		if baseRef == nil {
			baseRef, _ = url.Parse(work.URL)
		}
		resolveImg = func(rawSrc, alt string) (string, bool) {
			absURL := resolveURL(baseRef, rawSrc)
			if absURL == "" {
				return "", false
			}
			if existing, ok := imgMap[absURL]; ok {
				return "images/" + existing.Filename, true
			}
			img, err := c.fetchAndDecodeImage(ctx, absURL, len(work.Images)+1, logFn)
			if err != nil {
				if logFn != nil {
					logFn(fmt.Sprintf("Warning: skipped image %s (%v)", absURL, err))
				}
				return "", false
			}
			imgMap[absURL] = img
			work.Images = append(work.Images, img)
			return "images/" + img.Filename, true
		}
	}

	sanitizeWorkHTML(work, includeImages, resolveImg)
	return nil
}

// LoadFromHTMLFile parses a locally saved AO3 HTML document for offline conversion.
func LoadFromHTMLFile(filePath string) (*model.Work, map[int]model.Chapter, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, nil, fmt.Errorf("open HTML file: %w", err)
	}
	defer f.Close()
	return ParseWorkPage(f, "")
}

// FinalizeLocalWork applies chapter selection, sanitizes HTML to XHTML, and handles
// inline images for a work parsed from a local HTML file.
func (c *Client) FinalizeLocalWork(
	ctx context.Context,
	work *model.Work,
	cached map[int]model.Chapter,
	htmlFilePath string,
	selectedNums []int,
	includeImages bool,
	logFn func(string),
) error {
	selected := make([]model.Chapter, 0, len(selectedNums))
	for _, n := range selectedNums {
		ch, ok := cached[n]
		if !ok {
			return fmt.Errorf("chapter %d is not present in local HTML file %s", n, htmlFilePath)
		}
		selected = append(selected, ch)
	}
	work.Chapters = selected

	var resolveImg ImageResolver
	if includeImages {
		baseDir := filepath.Dir(htmlFilePath)
		imgMap := make(map[string]*model.EmbeddedImage)
		resolveImg = func(rawSrc, alt string) (string, bool) {
			if existing, ok := imgMap[rawSrc]; ok {
				return "images/" + existing.Filename, true
			}
			var img *model.EmbeddedImage
			var err error
			switch {
			case strings.HasPrefix(strings.ToLower(rawSrc), "data:"):
				img, err = decodeDataURIImage(rawSrc, len(work.Images)+1)
			case strings.HasPrefix(strings.ToLower(rawSrc), "http://") || strings.HasPrefix(strings.ToLower(rawSrc), "https://"):
				img, err = c.fetchAndDecodeImage(ctx, rawSrc, len(work.Images)+1, logFn)
			default:
				localPath := filepath.Join(baseDir, filepath.FromSlash(rawSrc))
				img, err = readLocalImage(localPath, rawSrc, len(work.Images)+1)
			}
			if err != nil {
				if logFn != nil {
					logFn(fmt.Sprintf("Warning: skipped image %s (%v)", rawSrc, err))
				}
				return "", false
			}
			imgMap[rawSrc] = img
			work.Images = append(work.Images, img)
			return "images/" + img.Filename, true
		}
	}

	sanitizeWorkHTML(work, includeImages, resolveImg)
	return nil
}

func sanitizeWorkHTML(work *model.Work, keepImages bool, resolveImg ImageResolver) {
	work.SummaryHTML = SanitizeXHTML(work.SummaryHTML, keepImages, resolveImg)
	work.StartNotesHTML = SanitizeXHTML(work.StartNotesHTML, keepImages, resolveImg)
	work.EndNotesHTML = SanitizeXHTML(work.EndNotesHTML, keepImages, resolveImg)
	for i := range work.Chapters {
		ch := &work.Chapters[i]
		ch.SummaryHTML = SanitizeXHTML(ch.SummaryHTML, keepImages, resolveImg)
		ch.StartNotesHTML = SanitizeXHTML(ch.StartNotesHTML, keepImages, resolveImg)
		ch.ContentHTML = SanitizeXHTML(ch.ContentHTML, keepImages, resolveImg)
		ch.EndNotesHTML = SanitizeXHTML(ch.EndNotesHTML, keepImages, resolveImg)
	}
}

func shouldFallbackToHTTP(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return false
	}
	return true
}

func (c *Client) doRequestWithHTTPFallback(ctx context.Context, targetURL, accept string, logFn func(string)) (*http.Response, string, error) {
	doGet := func(u string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", c.UserAgent)
		req.Header.Set("Accept", accept)
		req.Header.Set("Accept-Language", "en-US,en;q=0.8")
		return c.HTTPClient.Do(req)
	}

	resp, err := doGet(targetURL)
	if err == nil {
		return resp, targetURL, nil
	}

	if shouldFallbackToHTTP(ctx, err) && strings.HasPrefix(strings.ToLower(targetURL), "https://") {
		fallbackURL := "http://" + targetURL[len("https://"):]
		if logFn != nil {
			logFn(fmt.Sprintf("Warning: HTTPS connection failed (%v); falling back to HTTP (%s)...", err, fallbackURL))
		}
		fallbackResp, fallbackErr := doGet(fallbackURL)
		if fallbackErr == nil {
			if fallbackResp.StatusCode >= 500 {
				fallbackResp.Body.Close()
				return nil, targetURL, fmt.Errorf("HTTPS request %s failed (%v); HTTP fallback %s returned HTTP %d", targetURL, err, fallbackURL, fallbackResp.StatusCode)
			}
			if strings.HasPrefix(strings.ToLower(c.BaseURL), "https://") && strings.HasPrefix(targetURL, c.BaseURL) {
				c.BaseURL = "http://" + c.BaseURL[len("https://"):]
			}
			if c.DownloadBaseURL != "" && strings.HasPrefix(strings.ToLower(c.DownloadBaseURL), "https://") && strings.HasPrefix(targetURL, c.DownloadBaseURL) {
				c.DownloadBaseURL = "http://" + c.DownloadBaseURL[len("https://"):]
			}
			return fallbackResp, fallbackURL, nil
		}
		return nil, targetURL, fmt.Errorf("HTTPS request %s failed (%v); HTTP fallback %s also failed: %w", targetURL, err, fallbackURL, fallbackErr)
	}

	return nil, targetURL, fmt.Errorf("request %s failed: %w", targetURL, err)
}

func (c *Client) getWithRetry(ctx context.Context, targetURL string, logFn func(string)) ([]byte, error) {
	backoffs := []time.Duration{2 * time.Second, 5 * time.Second}
	var lastErr error

	for attempt := 0; attempt <= maxHTTPRetries; attempt++ {
		resp, effectiveURL, err := c.doRequestWithHTTPFallback(
			ctx,
			targetURL,
			"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
			logFn,
		)
		if err != nil {
			return nil, err
		}
		targetURL = effectiveURL

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read response from %s: %w", targetURL, readErr)
		}

		switch resp.StatusCode {
		case http.StatusOK:
			return body, nil
		case http.StatusNotFound:
			return nil, ErrWorkNotFound
		case http.StatusTooManyRequests, http.StatusServiceUnavailable:
			msg := strings.TrimSpace(string(body))
			if len(msg) > 180 {
				msg = msg[:180] + "..."
			}
			lastErr = fmt.Errorf("AO3 returned HTTP %d: %s", resp.StatusCode, msg)
			if attempt == maxHTTPRetries {
				if resp.StatusCode == http.StatusTooManyRequests {
					return nil, fmt.Errorf("%w\n\nAO3 routes automated/CLI tools to a dedicated bot-server pool, which is currently overloaded. Try again later during off-peak hours, or open the work's 'Entire Work' page (or Download -> HTML) in your browser, save it locally, and run: ao3-dl --from-html <saved_work.html>", lastErr)
				}
				return nil, lastErr
			}
			wait := backoffs[attempt]
			if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
				if secs, err := strconv.Atoi(ra); err == nil && secs > 0 {
					wait = time.Duration(secs) * time.Second
					if wait > maxRetryAfterDelay {
						wait = maxRetryAfterDelay
					}
				}
			}
			if logFn != nil {
				logFn(fmt.Sprintf("AO3 returned HTTP %d; waiting %s before retrying...", resp.StatusCode, wait.Round(100*time.Millisecond)))
			}
			if err := sleepCtx(ctx, wait); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("AO3 returned unexpected HTTP %d for %s", resp.StatusCode, targetURL)
		}
	}
	return nil, lastErr
}

func (c *Client) fetchAndDecodeImage(ctx context.Context, imgURL string, index int, logFn func(string)) (*model.EmbeddedImage, error) {
	if strings.HasPrefix(strings.ToLower(imgURL), "data:") {
		return decodeDataURIImage(imgURL, index)
	}

	imgCtx, cancel := context.WithTimeout(ctx, imageFetchTimeout)
	defer cancel()

	resp, effectiveURL, err := c.doRequestWithHTTPFallback(imgCtx, imgURL, "image/*,*/*;q=0.5", logFn)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageBytes {
		return nil, fmt.Errorf("image exceeds %d MiB limit", maxImageBytes>>20)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty image response")
	}

	return buildEmbeddedImage(data, resp.Header.Get("Content-Type"), effectiveURL, index)
}

func readLocalImage(localPath, origSrc string, index int) (*model.EmbeddedImage, error) {
	data, err := os.ReadFile(localPath)
	if err != nil {
		return nil, err
	}
	return buildEmbeddedImage(data, mime.TypeByExtension(filepath.Ext(localPath)), origSrc, index)
}

func decodeDataURIImage(dataURI string, index int) (*model.EmbeddedImage, error) {
	rest := strings.TrimPrefix(dataURI, "data:")
	meta, payload, ok := strings.Cut(rest, ",")
	if !ok {
		return nil, fmt.Errorf("malformed data URI")
	}
	isBase64 := strings.HasSuffix(strings.ToLower(meta), ";base64")
	mediaType := strings.TrimSuffix(meta, ";base64")
	var raw []byte
	var err error
	if isBase64 {
		raw, err = base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, err
		}
	} else {
		raw = []byte(payload)
	}
	return buildEmbeddedImage(raw, mediaType, dataURI, index)
}

func buildEmbeddedImage(data []byte, contentType, origURL string, index int) (*model.EmbeddedImage, error) {
	decoded, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("unsupported or invalid image data: %w", err)
	}

	ext := format
	mediaType := ""
	switch strings.ToLower(format) {
	case "jpeg":
		ext = "jpg"
		mediaType = "image/jpeg"
	case "png":
		mediaType = "image/png"
	case "gif":
		mediaType = "image/gif"
	case "webp":
		mediaType = "image/webp"
	default:
		if mt, _, err := mime.ParseMediaType(contentType); err == nil && strings.HasPrefix(mt, "image/") {
			mediaType = mt
		} else {
			mediaType = "image/" + ext
		}
	}

	if ext == "" {
		ext = strings.TrimPrefix(strings.ToLower(path.Ext(origURL)), ".")
		if ext == "" {
			ext = "img"
		}
	}

	return &model.EmbeddedImage{
		ID:          fmt.Sprintf("img_%03d", index),
		OriginalURL: origURL,
		Filename:    fmt.Sprintf("img_%03d.%s", index, ext),
		MediaType:   mediaType,
		Data:        data,
		Decoded:     decoded,
	}, nil
}

func resolveURL(base *url.URL, raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	if strings.EqualFold(u.Scheme, "data") {
		return raw
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return ""
	}
	return u.String()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
