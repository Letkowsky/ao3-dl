package prompt

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/letkowsky/ao3-dl/internal/model"
)

func TestSimplePromptsFlow(t *testing.T) {
	input := strings.Join([]string{
		"https://archiveofourown.org/works/12345678?view_full_work=true",
		"2",     // AZW3
		"1,3-4", // Chapters 1, 3, 4
		"n",     // Skip images
	}, "\n") + "\n"

	var out bytes.Buffer
	p := New(strings.NewReader(input), &out)
	if p.UseTUI {
		t.Fatalf("expected non-TTY reader to disable TUI")
	}

	rawURL, err := p.AskWorkURL()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rawURL, "12345678") {
		t.Errorf("unexpected URL: %q", rawURL)
	}

	format, err := p.AskFormat()
	if err != nil {
		t.Fatal(err)
	}
	if format != model.FormatAZW3 {
		t.Errorf("format = %q, want azw3", format)
	}

	w := &model.Work{
		Title: "Stars & Dust",
		ChapterIndex: []model.ChapterMeta{
			{Number: 1, Title: "One"},
			{Number: 2, Title: "Two"},
			{Number: 3, Title: "Three"},
			{Number: 4, Title: "Four"},
		},
	}
	nums, all, err := p.AskChapters(w)
	if err != nil {
		t.Fatal(err)
	}
	if all || !reflect.DeepEqual(nums, []int{1, 3, 4}) {
		t.Errorf("got nums=%v all=%v, want [1 3 4] false", nums, all)
	}

	incImg, err := p.AskIncludeImages()
	if err != nil {
		t.Fatal(err)
	}
	if incImg {
		t.Errorf("expected includeImages=false")
	}
}

func TestSimplePromptFormatHTMLAndDefaultImages(t *testing.T) {
	input := "html\n\n\n"
	var out bytes.Buffer
	p := New(strings.NewReader(input), &out)

	f, err := p.AskFormat()
	if err != nil || f != model.FormatHTML {
		t.Fatalf("got (%v, %v), want (html, nil)", f, err)
	}

	w := &model.Work{Title: "Oneshot", ChapterIndex: []model.ChapterMeta{{Number: 1, Title: "Oneshot"}}}
	nums, all, err := p.AskChapters(w)
	if err != nil || !all || !reflect.DeepEqual(nums, []int{1}) {
		t.Fatalf("got (%v, %v, %v), want ([1], true, nil)", nums, all, err)
	}

	// EOF is avoided by sending empty newline -> defaults to true (Y/n).
	inc, err := p.AskIncludeImages()
	if err != nil || !inc {
		t.Fatalf("got (%v, %v), want (true, nil)", inc, err)
	}
}
