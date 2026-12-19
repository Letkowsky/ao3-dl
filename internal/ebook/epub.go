package ebook

import (
	"archive/zip"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/letkowsky/ao3-dl/internal/ao3"
	"github.com/letkowsky/ao3-dl/internal/model"
)

type epubSection struct {
	id       string
	filename string
	title    string
	body     string
}

// WriteEPUB writes a spec-compliant EPUB 3.2 archive (with EPUB 2 toc.ncx compatibility).
func WriteEPUB(work *model.Work, opts model.ExportOptions, outPath string) error {
	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("create EPUB file: %w", err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	defer zw.Close()

	// Entry 0 MUST be uncompressed "mimetype" with no extra fields per OCF specification.
	mimeHeader := &zip.FileHeader{
		Name:   "mimetype",
		Method: zip.Store,
	}
	mw, err := zw.CreateHeader(mimeHeader)
	if err != nil {
		return err
	}
	if _, err := mw.Write([]byte("application/epub+zip")); err != nil {
		return err
	}

	if err := writeZipFile(zw, "META-INF/container.xml", containerXML); err != nil {
		return err
	}

	if err := writeZipFile(zw, "OEBPS/style.css", buildStylesheet(work, opts)); err != nil {
		return err
	}

	lang := work.Language
	if lang == "" {
		lang = "en"
	}

	var sections []epubSection
	sections = append(sections, epubSection{
		id:       "preface",
		filename: "preface.xhtml",
		title:    "Preface",
		body:     buildPrefaceBody(work, opts),
	})
	for _, ch := range work.Chapters {
		sections = append(sections, epubSection{
			id:       fmt.Sprintf("ch_%03d", ch.Number),
			filename: fmt.Sprintf("chapter_%03d.xhtml", ch.Number),
			title:    chapterHeading(work, ch),
			body:     buildChapterBody(work, ch),
		})
	}
	if shouldIncludeAfterword(work, opts) {
		sections = append(sections, epubSection{
			id:       "afterword",
			filename: "afterword.xhtml",
			title:    "Afterword",
			body:     buildAfterwordBody(work, opts),
		})
	}

	for _, sec := range sections {
		doc := wrapXHTMLDocument(lang, sec.title, "style.css", sec.body)
		if err := writeZipFile(zw, "OEBPS/"+sec.filename, doc); err != nil {
			return err
		}
	}

	if opts.IncludeImages {
		for _, img := range work.Images {
			iw, err := zw.Create("OEBPS/images/" + img.Filename)
			if err != nil {
				return err
			}
			if _, err := iw.Write(img.Data); err != nil {
				return err
			}
		}
	}

	bookID := fmt.Sprintf("urn:ao3:work:%s:%d", work.ID, deterministicUniqueID(work, opts))
	if err := writeZipFile(zw, "OEBPS/nav.xhtml", buildNavXHTML(lang, work.Title, sections)); err != nil {
		return err
	}
	if err := writeZipFile(zw, "OEBPS/toc.ncx", buildTOCNCX(bookID, work.Title, sections)); err != nil {
		return err
	}
	if err := writeZipFile(zw, "OEBPS/content.opf", buildContentOPF(bookID, lang, work, opts, sections)); err != nil {
		return err
	}

	if err := zw.Close(); err != nil {
		return fmt.Errorf("finalize EPUB archive: %w", err)
	}
	return f.Close()
}

const containerXML = `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>
`

func buildNavXHTML(lang, title string, sections []epubSection) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE html>` + "\n")
	b.WriteString(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="`)
	b.WriteString(ao3.EscapeXMLAttr(lang))
	b.WriteString(`" lang="`)
	b.WriteString(ao3.EscapeXMLAttr(lang))
	b.WriteString(`">` + "\n<head>\n")
	b.WriteString(`  <meta charset="UTF-8"/>` + "\n")
	b.WriteString(`  <title>`)
	b.WriteString(ao3.EscapeXMLText(title))
	b.WriteString(`</title>` + "\n")
	b.WriteString(`  <link rel="stylesheet" type="text/css" href="style.css"/>` + "\n")
	b.WriteString("</head>\n<body>\n")
	b.WriteString(`  <nav epub:type="toc" id="toc">` + "\n")
	b.WriteString("    <h1>Table of Contents</h1>\n    <ol>\n")
	for _, sec := range sections {
		b.WriteString(`      <li><a href="`)
		b.WriteString(ao3.EscapeXMLAttr(sec.filename))
		b.WriteString(`">`)
		b.WriteString(ao3.EscapeXMLText(sec.title))
		b.WriteString("</a></li>\n")
	}
	b.WriteString("    </ol>\n  </nav>\n</body>\n</html>\n")
	return b.String()
}

func buildTOCNCX(bookID, title string, sections []epubSection) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">` + "\n")
	b.WriteString("  <head>\n")
	b.WriteString(`    <meta name="dtb:uid" content="`)
	b.WriteString(ao3.EscapeXMLAttr(bookID))
	b.WriteString(`"/>` + "\n")
	b.WriteString(`    <meta name="dtb:depth" content="1"/>` + "\n")
	b.WriteString(`    <meta name="dtb:totalPageCount" content="0"/>` + "\n")
	b.WriteString(`    <meta name="dtb:maxPageNumber" content="0"/>` + "\n")
	b.WriteString("  </head>\n")
	b.WriteString("  <docTitle><text>")
	b.WriteString(ao3.EscapeXMLText(title))
	b.WriteString("</text></docTitle>\n")
	b.WriteString("  <navMap>\n")
	for i, sec := range sections {
		b.WriteString(fmt.Sprintf(`    <navPoint id="navPoint-%d" playOrder="%d">`+"\n", i+1, i+1))
		b.WriteString("      <navLabel><text>")
		b.WriteString(ao3.EscapeXMLText(sec.title))
		b.WriteString("</text></navLabel>\n")
		b.WriteString(`      <content src="`)
		b.WriteString(ao3.EscapeXMLAttr(sec.filename))
		b.WriteString(`"/>` + "\n")
		b.WriteString("    </navPoint>\n")
	}
	b.WriteString("  </navMap>\n</ncx>\n")
	return b.String()
}

func buildContentOPF(bookID, lang string, work *model.Work, opts model.ExportOptions, sections []epubSection) string {
	var b strings.Builder
	modified := time.Now().UTC().Format("2006-01-02T15:04:05Z")

	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">` + "\n")
	b.WriteString(`  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">` + "\n")
	b.WriteString(`    <dc:identifier id="uid">`)
	b.WriteString(ao3.EscapeXMLText(bookID))
	b.WriteString("</dc:identifier>\n")
	b.WriteString("    <dc:title>")
	b.WriteString(ao3.EscapeXMLText(work.Title))
	b.WriteString("</dc:title>\n")
	authors := work.Authors
	if len(authors) == 0 {
		authors = []string{"Anonymous"}
	}
	for _, author := range authors {
		b.WriteString("    <dc:creator>")
		b.WriteString(ao3.EscapeXMLText(author))
		b.WriteString("</dc:creator>\n")
	}
	b.WriteString("    <dc:language>")
	b.WriteString(ao3.EscapeXMLText(lang))
	b.WriteString("</dc:language>\n")
	b.WriteString("    <dc:publisher>Archive of Our Own</dc:publisher>\n")
	if work.URL != "" {
		b.WriteString("    <dc:source>")
		b.WriteString(ao3.EscapeXMLText(work.URL))
		b.WriteString("</dc:source>\n")
	}
	if !work.PublishedDate.IsZero() {
		b.WriteString("    <dc:date>")
		b.WriteString(work.PublishedDate.Format("2006-01-02"))
		b.WriteString("</dc:date>\n")
	}
	for _, subj := range collectSubjects(work) {
		b.WriteString("    <dc:subject>")
		b.WriteString(ao3.EscapeXMLText(subj))
		b.WriteString("</dc:subject>\n")
	}
	b.WriteString(`    <meta property="dcterms:modified">`)
	b.WriteString(modified)
	b.WriteString("</meta>\n")
	b.WriteString("  </metadata>\n")

	b.WriteString("  <manifest>\n")
	b.WriteString(`    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>` + "\n")
	b.WriteString(`    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>` + "\n")
	b.WriteString(`    <item id="style" href="style.css" media-type="text/css"/>` + "\n")
	for _, sec := range sections {
		b.WriteString(fmt.Sprintf(`    <item id="%s" href="%s" media-type="application/xhtml+xml"/>`+"\n",
			ao3.EscapeXMLAttr(sec.id), ao3.EscapeXMLAttr(sec.filename)))
	}
	if opts.IncludeImages {
		for _, img := range work.Images {
			b.WriteString(fmt.Sprintf(`    <item id="%s" href="images/%s" media-type="%s"/>`+"\n",
				ao3.EscapeXMLAttr(img.ID), ao3.EscapeXMLAttr(img.Filename), ao3.EscapeXMLAttr(img.MediaType)))
		}
	}
	b.WriteString("  </manifest>\n")

	b.WriteString(`  <spine toc="ncx">` + "\n")
	for _, sec := range sections {
		b.WriteString(fmt.Sprintf(`    <itemref idref="%s"/>`+"\n", ao3.EscapeXMLAttr(sec.id)))
	}
	b.WriteString("  </spine>\n")
	b.WriteString("</package>\n")
	return b.String()
}

func writeZipFile(zw *zip.Writer, name, content string) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write([]byte(content))
	return err
}
