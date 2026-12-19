package ebook

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"github.com/letkowsky/ao3-dl/internal/ao3"
	"github.com/letkowsky/ao3-dl/internal/model"
)

const standaloneHTMLCSS = `
:root {
  color-scheme: light dark;
}
body {
  max-width: 44rem;
  margin: 2rem auto;
  padding: 0 1.25rem 4rem;
  font-family: Georgia, "Times New Roman", serif;
  line-height: 1.65;
  color: #1c1c1e;
  background: #fafafa;
}
@media (prefers-color-scheme: dark) {
  body {
    color: #e5e5e7;
    background: #141416;
  }
  a {
    color: #7ab8ff;
  }
}
nav.toc {
  margin: 1.5rem 0;
  padding: 0.75rem 1.25rem;
  border: 1px solid currentColor;
  border-radius: 6px;
}
nav.toc h2 {
  margin-top: 0.25rem;
}
nav.toc ol {
  margin: 0.5rem 0;
  padding-left: 1.5rem;
}
section.chapter, section.afterword {
  margin-top: 2.5rem;
}
`

// WriteHTML writes a self-contained single-file offline HTML5 ebook.
// When opts.IncludeImages is true, images are embedded as base64 data URIs.
func WriteHTML(work *model.Work, opts model.ExportOptions, outPath string) error {
	replacements := make(map[string]string)
	if opts.IncludeImages {
		for _, img := range work.Images {
			if len(img.Data) == 0 {
				continue
			}
			mt := img.MediaType
			if mt == "" {
				mt = "application/octet-stream"
			}
			enc := base64.StdEncoding.EncodeToString(img.Data)
			replacements[img.Filename] = fmt.Sprintf(`src="data:%s;base64,%s"`, mt, enc)
		}
	}

	rewrite := func(s string) string {
		if len(replacements) == 0 {
			return s
		}
		return rewriteImageSrc(s, replacements)
	}

	lang := work.Language
	if lang == "" {
		lang = "en"
	}

	css := buildStylesheet(work, opts) + "\n" + standaloneHTMLCSS

	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n")
	b.WriteString(`<html lang="`)
	b.WriteString(ao3.EscapeXMLAttr(lang))
	b.WriteString(`">` + "\n<head>\n")
	b.WriteString(`  <meta charset="UTF-8"/>` + "\n")
	b.WriteString(`  <meta name="viewport" content="width=device-width, initial-scale=1"/>` + "\n")
	b.WriteString("  <title>")
	b.WriteString(ao3.EscapeXMLText(work.Title))
	b.WriteString("</title>\n")
	b.WriteString("  <style>\n")
	b.WriteString(css)
	b.WriteString("  </style>\n</head>\n<body>\n")

	b.WriteString(rewrite(buildPrefaceBody(work, opts)))

	if len(work.Chapters) > 1 {
		b.WriteString("\n<nav class=\"toc\">\n  <h2>Table of Contents</h2>\n  <ol>\n")
		for _, ch := range work.Chapters {
			b.WriteString(fmt.Sprintf(`    <li><a href="#ch-%d">%s</a></li>`+"\n", ch.Number, ao3.EscapeXMLText(chapterHeading(work, ch))))
		}
		if shouldIncludeAfterword(work, opts) {
			b.WriteString(`    <li><a href="#afterword">Afterword</a></li>` + "\n")
		}
		b.WriteString("  </ol>\n</nav>\n")
	}

	for _, ch := range work.Chapters {
		b.WriteString(fmt.Sprintf("\n<div id=\"ch-%d\">\n", ch.Number))
		b.WriteString(rewrite(buildChapterBody(work, ch)))
		b.WriteString("\n</div>\n")
	}

	if shouldIncludeAfterword(work, opts) {
		b.WriteString("\n<div id=\"afterword\">\n")
		b.WriteString(rewrite(buildAfterwordBody(work, opts)))
		b.WriteString("\n</div>\n")
	}

	b.WriteString("\n</body>\n</html>\n")

	if err := os.WriteFile(outPath, []byte(b.String()), 0o644); err != nil {
		return fmt.Errorf("write HTML file: %w", err)
	}
	return nil
}
