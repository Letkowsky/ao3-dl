package ao3

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestParseOneshot(t *testing.T) {
	f, err := os.Open("testdata/oneshot.html")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	work, chaps, err := ParseWorkPage(f, "111")
	if err != nil {
		t.Fatalf("ParseWorkPage failed: %v", err)
	}
	if work.Title != "Midnight Tea" {
		t.Errorf("title = %q, want Midnight Tea", work.Title)
	}
	if len(work.Authors) != 1 || work.Authors[0] != "Jane_Doe" {
		t.Errorf("authors = %v, want [Jane_Doe]", work.Authors)
	}
	if work.Language != "en" {
		t.Errorf("language = %q, want en", work.Language)
	}
	if work.Words != "1,250" {
		t.Errorf("words = %q, want 1,250", work.Words)
	}
	if len(chaps) != 1 {
		t.Fatalf("expected 1 chapter, got %d", len(chaps))
	}
	if strings.Contains(chaps[1].ContentHTML, "Work Text:") {
		t.Errorf("landmark heading should have been removed: %q", chaps[1].ContentHTML)
	}
	if !strings.Contains(work.WorkSkinCSS, ".callout") {
		t.Errorf("expected work skin CSS to be extracted")
	}

	sanitized := SanitizeXHTML(chaps[1].ContentHTML, false, nil)
	if strings.Contains(sanitized, "&nbsp;") || strings.Contains(sanitized, "&mdash;") {
		t.Errorf("HTML named entities must be decoded for XHTML5: %q", sanitized)
	}
	if !strings.Contains(sanitized, "<hr/>") || !strings.Contains(sanitized, "<br/>") {
		t.Errorf("void elements must be self-closed: %q", sanitized)
	}
}

func TestParseMultiChapterAndNavigate(t *testing.T) {
	f, err := os.Open("testdata/multichapter_ch1.html")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	work, chaps, err := ParseWorkPage(f, "12345678")
	if err != nil {
		t.Fatalf("ParseWorkPage failed: %v", err)
	}
	if work.Title != "Stars & Dust" {
		t.Errorf("title = %q, want Stars & Dust", work.Title)
	}
	if len(work.ChapterIndex) != 4 {
		t.Fatalf("chapter index len = %d, want 4", len(work.ChapterIndex))
	}
	if chaps[1].Title != "First Light" {
		t.Errorf("chapter 1 title = %q, want First Light (no duplicate prefix)", chaps[1].Title)
	}
	if !strings.Contains(chaps[1].EndNotesHTML, "Ch 1 end note") {
		t.Errorf("chapter 1 endnotes missing: %q", chaps[1].EndNotesHTML)
	}

	nf, err := os.Open("testdata/navigate.html")
	if err != nil {
		t.Fatal(err)
	}
	defer nf.Close()

	navIdx, err := ParseNavigatePage(nf)
	if err != nil {
		t.Fatalf("ParseNavigatePage failed: %v", err)
	}
	if len(navIdx) != 4 {
		t.Fatalf("navIdx len = %d, want 4", len(navIdx))
	}
	if navIdx[1].Title != "Orbit Around Kepler" || navIdx[1].PublishDate != "2024-01-20" || navIdx[1].ID != "102" {
		t.Errorf("unexpected navIdx[1]: %+v", navIdx[1])
	}
}

func TestParseAdultGate(t *testing.T) {
	f, err := os.Open("testdata/adult_gate.html")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	_, _, err = ParseWorkPage(f, "12345678")
	if !errors.Is(err, ErrAdultWarning) {
		t.Fatalf("expected ErrAdultWarning, got %v", err)
	}
}

func TestParseDownloadHTML(t *testing.T) {
	htmlDoc := `<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">
<html xmlns="http://www.w3.org/1999/xhtml" xml:lang="en" lang="en">
<body>
<div id="preface">
  <p class="message"><b>Test Work</b><br/>Posted at <a href="https://archiveofourown.org/works/12345678">link</a>.</p>
  <div class="meta">
    <dl class="tags">
      <dt>Rating:</dt><dd><a href="#">Teen And Up Audiences</a></dd>
      <dt>Language:</dt><dd>English</dd>
      <dt>Series:</dt><dd>Part 3 of <a href="https://archiveofourown.org/series/785733">The White Lion</a></dd>
      <dt>Stats:</dt><dd>Published: 2017-10-13 Completed: 2018-02-21 Words: 22,543 Chapters: 3/3</dd>
    </dl>
    <h1>Test Work</h1>
    <div class="byline">by <a rel="author" href="#">AuthorOne</a></div>
  </div>
</div>
<div id="chapters" class="userstuff">
  <div class="meta group"><h2 class="heading">Chapter 1: Episode 1</h2></div>
  <div class="userstuff"><p>Chapter 1 text.</p></div>
  <div class="meta group">
    <h2 class="heading">Chapter 2: Episode 2</h2>
    <p>Chapter Notes</p>
    <blockquote class="userstuff"><p>Ch 2 opening note should NOT leak into Ch 1 endnotes.</p></blockquote>
  </div>
  <div class="userstuff"><p>Chapter 2 text.</p></div>
  <div class="meta group">
    <h2 class="heading">Chapter 3: Episode 3</h2>
    <p>Chapter Notes</p>
    <blockquote class="userstuff"><p>Ch 3 opening note.</p></blockquote>
  </div>
  <div class="userstuff"><p>Chapter 3 text.</p></div>
  <div class="meta" id="endnotes3">
    <p>Chapter End Notes</p>
    <blockquote class="userstuff"><p>Actual Ch 3 endnote.</p></blockquote>
  </div>
</div>
</body>
</html>`

	work, chaps, err := ParseWorkPage(strings.NewReader(htmlDoc), "12345678")
	if err != nil {
		t.Fatalf("ParseWorkPage failed: %v", err)
	}
	if work.Language != "en" {
		t.Errorf("language = %q, want en", work.Language)
	}
	if len(work.Series) != 1 || work.Series[0] != "Part 3 of The White Lion" {
		t.Errorf("series = %v, want [Part 3 of The White Lion]", work.Series)
	}
	if len(chaps) != 3 {
		t.Fatalf("expected 3 chapters, got %d", len(chaps))
	}
	if chaps[1].EndNotesHTML != "" {
		t.Errorf("ch1 EndNotesHTML should be empty, got %q", chaps[1].EndNotesHTML)
	}
	if chaps[2].EndNotesHTML != "" {
		t.Errorf("ch2 EndNotesHTML should be empty, got %q", chaps[2].EndNotesHTML)
	}
	if !strings.Contains(chaps[2].StartNotesHTML, "Ch 2 opening note") {
		t.Errorf("ch2 StartNotesHTML missing: %q", chaps[2].StartNotesHTML)
	}
	if !strings.Contains(chaps[3].EndNotesHTML, "Actual Ch 3 endnote") {
		t.Errorf("ch3 EndNotesHTML missing: %q", chaps[3].EndNotesHTML)
	}
}
