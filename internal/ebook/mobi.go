package ebook

import (
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/leotaku/mobi/pdb"
	"github.com/leotaku/mobi/records"
	t "github.com/leotaku/mobi/types"
	"golang.org/x/text/language"

	"github.com/letkowsky/ao3-dl/internal/ao3"
	"github.com/letkowsky/ao3-dl/internal/model"
)

const mobiTextRecordSize = 0x1000 // 4096 bytes

// WriteMOBI writes a pure-Go classic Mobipocket (MOBI 6) PalmDB ebook for
// broad compatibility with legacy Kindle and Mobipocket readers.
func WriteMOBI(work *model.Work, opts model.ExportOptions, outPath string) error {
	replacements := make(map[string]string)
	var mobiImages []image.Image
	if opts.IncludeImages {
		for _, img := range work.Images {
			if img.Decoded == nil {
				continue
			}
			mobiImages = append(mobiImages, flattenOnWhite(img.Decoded))
			replacements[img.Filename] = fmt.Sprintf(`recindex="%05d"`, len(mobiImages))
		}
	}

	rewrite := func(s string) string {
		if len(replacements) == 0 {
			return s
		}
		return rewriteImageSrc(s, replacements)
	}

	htmlText := buildMOBIHTML(work, opts, rewrite)
	textRecords := splitUTF8Records([]byte(htmlText), mobiTextRecordSize)

	db := pdb.NewDatabase(work.Title, time.Now().UTC())

	null := mobi6NullRecord{
		PalmDocHeader: t.NewPalmDocHeader(),
		MOBIHeader:    t.NewMOBIHeader(),
		FullName:      work.Title,
		EXTHSection:   records.NewEXTHSection(),
	}
	null.PalmDocHeader.Compression = 1 // Uncompressed PalmDOC
	null.PalmDocHeader.RecordSize = mobiTextRecordSize
	null.PalmDocHeader.TextLength = uint32(len(htmlText))
	null.PalmDocHeader.TextRecordCount = uint16(len(textRecords))

	null.MOBIHeader.TextEncoding = 65001 // UTF-8
	null.MOBIHeader.FileVersion = 6
	null.MOBIHeader.MinVersion = 6
	null.MOBIHeader.UniqueID = deterministicUniqueID(work, opts)
	null.MOBIHeader.ExtraRecordDataFlags = 0

	langTag := parseLanguageTag(work.Language)
	langBase, _ := langTag.Base()
	null.MOBIHeader.Locale = mobiLocale(langTag)

	authors := work.Authors
	if len(authors) == 0 {
		authors = []string{"Anonymous"}
	}
	null.EXTHSection.AddString(t.EXTHTitle, work.Title)
	null.EXTHSection.AddString(t.EXTHUpdatedTitle, work.Title)
	null.EXTHSection.AddString(t.EXTHAuthor, authors...)
	null.EXTHSection.AddString(t.EXTHPublisher, "Archive of Our Own")
	if len(work.Fandoms) > 0 {
		null.EXTHSection.AddString(t.EXTHSubject, strings.Join(work.Fandoms, ", "))
	}
	null.EXTHSection.AddString(t.EXTHLanguage, langBase.String())
	null.EXTHSection.AddString(t.EXTHDocType, "EBOK")
	if !work.PublishedDate.IsZero() {
		null.EXTHSection.AddString(t.EXTHPublishingDate, work.PublishedDate.Format("2006-01-02T15:04:05.000000+00:00"))
	}

	// Reserve record 0 (replaced after indices are known).
	db.AddRecord(null)

	// Text records (1..N).
	for _, rec := range textRecords {
		db.AddRecord(rec)
	}
	if len(textRecords) > 0 {
		null.MOBIHeader.FirstContentRecordNumberOrFDSTNumberMSB = 1
		null.MOBIHeader.LastContentRecordNumberOrFDSTNumberLSB = uint16(len(textRecords))
		if rem := len(textRecords[len(textRecords)-1]) % 4; rem != 0 {
			db.AddRecord(make(pdb.RawRecord, 4-rem))
		}
	}

	null.MOBIHeader.FirstNonBookIndex = uint32(db.Idx() + 1)

	// Image records.
	if len(mobiImages) > 0 {
		null.MOBIHeader.FirstImageIndex = uint32(db.Idx() + 1)
		for _, img := range mobiImages {
			db.AddRecord(records.NewImageRecord(img))
		}
	}

	// FLIS, FCIS, and EOF records.
	db.AddRecord(t.NewFLISRecord())
	null.MOBIHeader.FLISRecordCount = 1
	null.MOBIHeader.FLISRecordNumber = uint32(db.Idx())

	db.AddRecord(t.NewFCISRecord(uint32(len(htmlText))))
	null.MOBIHeader.FCISRecordCount = 1
	null.MOBIHeader.FCISRecordNumber = uint32(db.Idx())

	db.AddRecord(t.EOFRecord)
	db.ReplaceRecord(0, null)

	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("create MOBI file: %w", err)
	}
	defer f.Close()

	if err := db.Write(f); err != nil {
		return fmt.Errorf("write MOBI PalmDB: %w", err)
	}
	return f.Close()
}

type mobi6NullRecord struct {
	PalmDocHeader t.PalmDocHeader
	MOBIHeader    t.MOBIHeader
	FullName      string
	EXTHSection   records.EXTHSection
}

func (n mobi6NullRecord) Write(w io.Writer) error {
	n.MOBIHeader.FullNameOffset = uint32(t.PalmDocHeaderLength + t.MOBIHeaderLength + n.EXTHSection.Length())
	n.MOBIHeader.FullNameLength = uint32(len(n.FullName))

	if err := binary.Write(w, pdb.Endian, n.PalmDocHeader); err != nil {
		return err
	}
	if err := binary.Write(w, pdb.Endian, n.MOBIHeader); err != nil {
		return err
	}
	if err := n.EXTHSection.Write(w); err != nil {
		return err
	}
	if _, err := w.Write([]byte(n.FullName)); err != nil {
		return err
	}
	pad := make([]byte, records.NullPaddingLength)
	_, err := w.Write(pad)
	return err
}

func buildMOBIHTML(work *model.Work, opts model.ExportOptions, rewrite func(string) string) string {
	var b strings.Builder
	b.WriteString(`<html><head><title>`)
	b.WriteString(ao3.EscapeXMLText(work.Title))
	b.WriteString(`</title></head><body>`)

	b.WriteString(rewrite(buildPrefaceBody(work, opts)))

	if len(work.Chapters) > 1 {
		b.WriteString(`<mbp:pagebreak/><h2>Table of Contents</h2><ul>`)
		for _, ch := range work.Chapters {
			b.WriteString(fmt.Sprintf(`<li><a href="#ch-%d">%s</a></li>`, ch.Number, ao3.EscapeXMLText(chapterHeading(work, ch))))
		}
		b.WriteString(`</ul>`)
	}

	for _, ch := range work.Chapters {
		b.WriteString(`<mbp:pagebreak/>`)
		b.WriteString(fmt.Sprintf(`<a id="ch-%d"></a>`, ch.Number))
		b.WriteString(rewrite(buildChapterBody(work, ch)))
	}

	if shouldIncludeAfterword(work, opts) {
		b.WriteString(`<mbp:pagebreak/>`)
		b.WriteString(rewrite(buildAfterwordBody(work, opts)))
	}

	b.WriteString(`</body></html>`)
	return b.String()
}

// splitUTF8Records chunks data into records <= maxSize bytes without splitting multi-byte UTF-8 runes.
func splitUTF8Records(data []byte, maxSize int) []pdb.RawRecord {
	if len(data) == 0 {
		return nil
	}
	var out []pdb.RawRecord
	offset := 0
	for offset < len(data) {
		end := offset + maxSize
		if end >= len(data) {
			out = append(out, pdb.RawRecord(data[offset:]))
			break
		}
		// Walk back to the start of a UTF-8 rune if we landed mid-rune.
		for end > offset && !utf8.RuneStart(data[end]) {
			end--
		}
		if end == offset {
			_, size := utf8.DecodeRune(data[offset:])
			end = offset + size
		}
		out = append(out, pdb.RawRecord(data[offset:end]))
		offset = end
	}
	return out
}

func mobiLocale(tag language.Tag) uint32 {
	base, _ := tag.Base()
	switch base.String() {
	case "en":
		return 0x0409 // en-US
	case "de":
		return 0x0407
	case "fr":
		return 0x040c
	case "es":
		return 0x040a
	case "it":
		return 0x0410
	case "pt":
		return 0x0816
	case "ru":
		return 0x0419
	case "ja":
		return 0x0411
	case "zh":
		return 0x0804
	case "ko":
		return 0x0412
	case "pl":
		return 0x0415
	default:
		return 0x0409
	}
}
