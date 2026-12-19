package ebook

import (
	"fmt"
	"image"
	"os"
	"strings"
	"text/template"
	"time"

	"github.com/leotaku/mobi"
	"github.com/leotaku/mobi/records"

	"github.com/letkowsky/ao3-dl/internal/ao3"
	"github.com/letkowsky/ao3-dl/internal/model"
)

// xmlSafeKF8Template matches leotaku/mobi's default template while XML-escaping
// Mobi.Title so titles containing "&", "<", or ">" produce valid KF8 skeleton XML.
var xmlSafeKF8Template = template.Must(
	template.New("kf8-safe").Funcs(template.FuncMap{
		"inc":       func(i int) int { return i + 1 },
		"base32":    func(i int) string { return records.To32(i) },
		"xmlEscape": ao3.EscapeXMLText,
	}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
  <head>
    <title>{{ .Mobi.Title | xmlEscape }}</title>
    <meta http-equiv="Content-Type" content="text/html; charset=utf-8"/>
    {{- range $i, $_ := .Mobi.CSSFlows }}
    <link rel="stylesheet" type="text/css" href="kindle:flow:{{ $i | inc | base32 }}?mime=text/css"/>
    {{- end }}
  </head>
  <body aid="{{ .Chunk.ID | base32 }}">
  </body>
</html>`),
)

// WriteAZW3 writes a pure-Go Kindle Format 8 (KF8 / .azw3) PalmDB ebook.
func WriteAZW3(work *model.Work, opts model.ExportOptions, outPath string) error {
	replacements := make(map[string]string)
	var mobiImages []image.Image
	if opts.IncludeImages {
		for _, img := range work.Images {
			if img.Decoded == nil {
				continue
			}
			// Flatten transparency onto white before JFIF JPEG encoding.
			mobiImages = append(mobiImages, flattenOnWhite(img.Decoded))
			// leotaku/mobi uses 1-indexed 4-character base32 IDs for kindle:embed URIs.
			embedID := records.To32(len(mobiImages))
			replacements[img.Filename] = fmt.Sprintf(`src="kindle:embed:%s"`, embedID)
		}
	}

	rewrite := func(s string) string {
		if len(replacements) == 0 {
			return s
		}
		return rewriteImageSrc(s, replacements)
	}

	chapters := []mobi.Chapter{
		{
			Title:  "Preface",
			Chunks: mobi.Chunks(rewrite(buildPrefaceBody(work, opts))),
		},
	}
	for _, ch := range work.Chapters {
		chapters = append(chapters, mobi.Chapter{
			Title:  chapterHeading(work, ch),
			Chunks: mobi.Chunks(rewrite(buildChapterBody(work, ch))),
		})
	}
	if shouldIncludeAfterword(work, opts) {
		chapters = append(chapters, mobi.Chapter{
			Title:  "Afterword",
			Chunks: mobi.Chunks(rewrite(buildAfterwordBody(work, opts))),
		})
	}

	authors := work.Authors
	if len(authors) == 0 {
		authors = []string{"Anonymous"}
	}

	pubDate := work.PublishedDate
	if pubDate.IsZero() {
		pubDate = time.Now().UTC()
	}

	mb := mobi.Book{
		Title:         work.Title,
		Authors:       authors,
		Publisher:     "Archive of Our Own",
		Subject:       strings.Join(work.Fandoms, ", "),
		CreatedDate:   time.Now().UTC(),
		PublishedDate: pubDate,
		DocType:       "EBOK",
		Language:      parseLanguageTag(work.Language),
		Chapters:      chapters,
		CSSFlows:      []string{buildStylesheet(work, opts)},
		Images:        mobiImages,
		UniqueID:      deterministicUniqueID(work, opts),
	}
	mb = mb.OverrideTemplate(*xmlSafeKF8Template)

	db := mb.Realize()

	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("create AZW3 file: %w", err)
	}
	defer f.Close()

	if err := db.Write(f); err != nil {
		return fmt.Errorf("write AZW3 PalmDB: %w", err)
	}
	return f.Close()
}
