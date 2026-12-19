package ebook

import (
	"fmt"
	"hash/fnv"
	"image"
	"image/draw"
	"regexp"
	"strings"

	"golang.org/x/text/language"

	"github.com/letkowsky/ao3-dl/internal/ao3"
	"github.com/letkowsky/ao3-dl/internal/model"
)

// Write dispatches export to the requested format writer.
func Write(work *model.Work, opts model.ExportOptions, outPath string) error {
	switch opts.Format {
	case model.FormatEPUB:
		return WriteEPUB(work, opts, outPath)
	case model.FormatAZW3:
		return WriteAZW3(work, opts, outPath)
	case model.FormatMOBI:
		return WriteMOBI(work, opts, outPath)
	case model.FormatHTML:
		return WriteHTML(work, opts, outPath)
	default:
		return fmt.Errorf("unsupported export format %q", opts.Format)
	}
}

// baseBookCSS is dark-mode friendly reader CSS modeled after AO3's clean download layout.
const baseBookCSS = `
body {
  line-height: 1.5;
  margin: 1em;
}
h1, h2, h3, h4 {
  line-height: 1.25;
  margin-top: 1.2em;
  margin-bottom: 0.5em;
}
.preface-title {
  text-align: center;
  margin-bottom: 0.25em;
}
.byline {
  text-align: center;
  font-style: italic;
  margin-top: 0;
  margin-bottom: 1.2em;
}
.origin {
  text-align: center;
  font-size: 0.9em;
  margin-bottom: 1.2em;
}
.selection-note {
  text-align: center;
  font-weight: bold;
  margin: 0.75em 0;
}
dl.meta {
  border-top: 1px solid currentColor;
  border-bottom: 1px solid currentColor;
  padding: 0.6em 0;
  margin: 1em 0;
  font-size: 0.92em;
}
dl.meta dt {
  font-weight: bold;
  margin-top: 0.45em;
}
dl.meta dd {
  margin: 0.1em 0 0.25em 1.2em;
}
.notes-box, .summary-box {
  margin: 1em 0;
}
blockquote.userstuff {
  border-left: 3px solid currentColor;
  padding-left: 0.9em;
  margin: 0.5em 0 1em 0.5em;
}
.chapter-header {
  border-bottom: 1px solid currentColor;
  padding-bottom: 0.5em;
  margin-bottom: 1em;
}
.chapter-title {
  text-align: center;
}
.chapter-endnotes {
  border-top: 1px solid currentColor;
  margin-top: 1.5em;
  padding-top: 0.75em;
  font-size: 0.95em;
}
hr {
  border: 0;
  border-top: 1px solid currentColor;
  width: 50%;
  margin: 1.5em auto;
}
img {
  max-width: 100%;
  height: auto;
  display: block;
  margin: 0.8em auto;
}
.userstuff p {
  margin: 0.75em 0;
}
`

func buildStylesheet(work *model.Work, opts model.ExportOptions) string {
	css := strings.TrimSpace(baseBookCSS)
	if opts.IncludeWorkSkin && strings.TrimSpace(work.WorkSkinCSS) != "" {
		css += "\n\n/* Creator Work Skin */\n" + strings.TrimSpace(work.WorkSkinCSS)
	}
	return css + "\n"
}

func buildPrefaceBody(work *model.Work, opts model.ExportOptions) string {
	var b strings.Builder
	b.WriteString(`<section class="preface">`)
	b.WriteString(`<h1 class="preface-title">`)
	b.WriteString(ao3.EscapeXMLText(work.Title))
	b.WriteString(`</h1>`)

	authors := "Anonymous"
	if len(work.Authors) > 0 {
		authors = strings.Join(work.Authors, ", ")
	}
	b.WriteString(`<p class="byline">by `)
	b.WriteString(ao3.EscapeXMLText(authors))
	b.WriteString(`</p>`)

	if work.URL != "" {
		b.WriteString(`<p class="origin">Originally posted on Archive of Our Own: <a href="`)
		b.WriteString(ao3.EscapeXMLAttr(work.URL))
		b.WriteString(`">`)
		b.WriteString(ao3.EscapeXMLText(work.URL))
		b.WriteString(`</a></p>`)
	}

	if !opts.AllChapters && work.TotalChapters() > 1 && len(work.Chapters) > 0 {
		nums := make([]int, 0, len(work.Chapters))
		for _, ch := range work.Chapters {
			nums = append(nums, ch.Number)
		}
		b.WriteString(`<p class="selection-note">Selected Chapters: `)
		b.WriteString(ao3.EscapeXMLText(model.FormatChapterRange(nums)))
		b.WriteString(fmt.Sprintf(" of %d</p>", work.TotalChapters()))
	}

	b.WriteString(`<dl class="meta">`)
	writeMetaRow(&b, "Rating", work.Rating)
	writeMetaRow(&b, "Archive Warning", work.Warnings)
	writeMetaRow(&b, "Category", work.Categories)
	writeMetaRow(&b, "Fandom", work.Fandoms)
	writeMetaRow(&b, "Relationship", work.Relationships)
	writeMetaRow(&b, "Character", work.Characters)
	writeMetaRow(&b, "Additional Tags", work.FreeformTags)
	if work.Language != "" {
		writeMetaRow(&b, "Language", []string{work.Language})
	}
	writeMetaRow(&b, "Series", work.Series)
	if work.Stats != "" {
		writeMetaRow(&b, "Stats", []string{work.Stats})
	}
	b.WriteString(`</dl>`)

	if work.SummaryHTML != "" {
		b.WriteString(`<div class="summary-box"><h2>Summary</h2><blockquote class="userstuff">`)
		b.WriteString(work.SummaryHTML)
		b.WriteString(`</blockquote></div>`)
	}
	if work.StartNotesHTML != "" {
		b.WriteString(`<div class="notes-box"><h2>Notes</h2><blockquote class="userstuff">`)
		b.WriteString(work.StartNotesHTML)
		b.WriteString(`</blockquote></div>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}

func chapterHeading(work *model.Work, ch model.Chapter) string {
	if work.TotalChapters() == 1 && len(work.Chapters) == 1 {
		if ch.Title != "" {
			return ch.Title
		}
		return work.Title
	}
	if ch.Title != "" {
		return fmt.Sprintf("Chapter %d: %s", ch.Number, ch.Title)
	}
	return fmt.Sprintf("Chapter %d", ch.Number)
}

func buildChapterBody(work *model.Work, ch model.Chapter) string {
	var b strings.Builder
	b.WriteString(`<section class="chapter">`)
	b.WriteString(`<div class="chapter-header">`)
	b.WriteString(`<h2 class="chapter-title">`)
	b.WriteString(ao3.EscapeXMLText(chapterHeading(work, ch)))
	b.WriteString(`</h2>`)
	if ch.Byline != "" {
		b.WriteString(`<p class="byline">`)
		b.WriteString(ao3.EscapeXMLText(ch.Byline))
		b.WriteString(`</p>`)
	}
	if ch.SummaryHTML != "" {
		b.WriteString(`<div class="summary-box"><h3>Summary</h3><blockquote class="userstuff">`)
		b.WriteString(ch.SummaryHTML)
		b.WriteString(`</blockquote></div>`)
	}
	if ch.StartNotesHTML != "" {
		b.WriteString(`<div class="notes-box"><h3>Chapter Notes</h3><blockquote class="userstuff">`)
		b.WriteString(ch.StartNotesHTML)
		b.WriteString(`</blockquote></div>`)
	}
	b.WriteString(`</div>`)

	b.WriteString(`<div class="userstuff">`)
	b.WriteString(ch.ContentHTML)
	b.WriteString(`</div>`)

	if ch.EndNotesHTML != "" {
		b.WriteString(`<div class="chapter-endnotes"><h3>Chapter End Notes</h3><blockquote class="userstuff">`)
		b.WriteString(ch.EndNotesHTML)
		b.WriteString(`</blockquote></div>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}

func shouldIncludeAfterword(work *model.Work, opts model.ExportOptions) bool {
	if work.EndNotesHTML != "" {
		if opts.AllChapters {
			return true
		}
		lastTotal := work.TotalChapters()
		for _, ch := range work.Chapters {
			if ch.Number == lastTotal {
				return true
			}
		}
	}
	return work.URL != ""
}

func buildAfterwordBody(work *model.Work, opts model.ExportOptions) string {
	var b strings.Builder
	b.WriteString(`<section class="afterword">`)
	b.WriteString(`<h2>Afterword</h2>`)

	showEndNotes := work.EndNotesHTML != "" && opts.AllChapters
	if work.EndNotesHTML != "" && !showEndNotes {
		lastTotal := work.TotalChapters()
		for _, ch := range work.Chapters {
			if ch.Number == lastTotal {
				showEndNotes = true
				break
			}
		}
	}
	if showEndNotes {
		b.WriteString(`<div class="notes-box"><h3>Work End Notes</h3><blockquote class="userstuff">`)
		b.WriteString(work.EndNotesHTML)
		b.WriteString(`</blockquote></div>`)
	}
	if work.URL != "" {
		b.WriteString(`<p>Please visit the original work on Archive of Our Own to leave kudos or a comment: <a href="`)
		b.WriteString(ao3.EscapeXMLAttr(work.URL))
		b.WriteString(`">`)
		b.WriteString(ao3.EscapeXMLText(work.URL))
		b.WriteString(`</a></p>`)
	}
	b.WriteString(`</section>`)
	return b.String()
}

func writeMetaRow(b *strings.Builder, label string, values []string) {
	if len(values) == 0 {
		return
	}
	b.WriteString(`<dt>`)
	b.WriteString(ao3.EscapeXMLText(label))
	b.WriteString(`:</dt><dd>`)
	b.WriteString(ao3.EscapeXMLText(strings.Join(values, ", ")))
	b.WriteString(`</dd>`)
}

func wrapXHTMLDocument(lang, title, cssHref, body string) string {
	if lang == "" {
		lang = "en"
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE html>` + "\n")
	b.WriteString(`<html xmlns="http://www.w3.org/1999/xhtml" xml:lang="`)
	b.WriteString(ao3.EscapeXMLAttr(lang))
	b.WriteString(`" lang="`)
	b.WriteString(ao3.EscapeXMLAttr(lang))
	b.WriteString(`">` + "\n<head>\n")
	b.WriteString(`  <meta charset="UTF-8"/>` + "\n")
	b.WriteString(`  <title>`)
	b.WriteString(ao3.EscapeXMLText(title))
	b.WriteString(`</title>` + "\n")
	if cssHref != "" {
		b.WriteString(`  <link rel="stylesheet" type="text/css" href="`)
		b.WriteString(ao3.EscapeXMLAttr(cssHref))
		b.WriteString(`"/>` + "\n")
	}
	b.WriteString(`</head>` + "\n<body>\n")
	b.WriteString(body)
	b.WriteString("\n</body>\n</html>\n")
	return b.String()
}

func deterministicUniqueID(work *model.Work, opts model.ExportOptions) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(work.ID))
	_, _ = h.Write([]byte("|"))
	_, _ = h.Write([]byte(work.Title))
	_, _ = h.Write([]byte("|"))
	for _, ch := range work.Chapters {
		_, _ = fmt.Fprintf(h, "%d,", ch.Number)
	}
	_ = opts
	id := h.Sum32()
	if id == 0 {
		return 1
	}
	return id
}

func parseLanguageTag(code string) language.Tag {
	if strings.TrimSpace(code) == "" {
		return language.English
	}
	if tag, err := language.Parse(code); err == nil {
		return tag
	}
	return language.English
}

func collectSubjects(work *model.Work) []string {
	var subjects []string
	subjects = append(subjects, work.Fandoms...)
	subjects = append(subjects, work.Rating...)
	subjects = append(subjects, work.Relationships...)
	subjects = append(subjects, work.Characters...)
	subjects = append(subjects, work.FreeformTags...)
	return subjects
}

// flattenOnWhite composites an image onto an opaque white RGBA canvas so
// transparent PNG/GIF assets don't turn black when converted to JPEG in KF8/MOBI.
func flattenOnWhite(src image.Image) image.Image {
	bounds := src.Bounds()
	dst := image.NewRGBA(bounds)
	draw.Draw(dst, bounds, image.White, image.Point{}, draw.Src)
	draw.Draw(dst, bounds, src, bounds.Min, draw.Over)
	return dst
}

var imgSrcRe = regexp.MustCompile(`src="images/([^"]+)"`)

func rewriteImageSrc(htmlBody string, replacements map[string]string) string {
	return imgSrcRe.ReplaceAllStringFunc(htmlBody, func(match string) string {
		m := imgSrcRe.FindStringSubmatch(match)
		if len(m) != 2 {
			return match
		}
		if rep, ok := replacements[m[1]]; ok {
			return rep
		}
		return match
	})
}
