package ebook

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/leotaku/mobi/pdb"

	"github.com/letkowsky/ao3-dl/internal/model"
)

func sampleWork(t *testing.T, includeImg bool) *model.Work {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 20, G: 120, B: 220, A: 200})
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	ch2Body := `<p>UNIQUE_CH2_CONTENT — drifting across the stars &amp; nebula.</p>`
	var images []*model.EmbeddedImage
	if includeImg {
		ch2Body += `<p><img src="images/img_001.png" alt="Orbit diagram"/></p>`
		images = append(images, &model.EmbeddedImage{
			ID:        "img_001",
			Filename:  "img_001.png",
			MediaType: "image/png",
			Data:      buf.Bytes(),
			Decoded:   img,
		})
	}

	return &model.Work{
		ID:             "12345678",
		URL:            "https://archiveofourown.org/works/12345678",
		Title:          "Stars & Dust",
		Authors:        []string{"A_Writer"},
		Language:       "en",
		Rating:         []string{"Teen And Up Audiences"},
		Fandoms:        []string{"Starlight Saga"},
		FreeformTags:   []string{"Sci-Fi", "Hope"},
		Stats:          "Published: 2024-01-10 | Words: 4,800 | Chapters: 3/3",
		PublishedDate:  time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC),
		SummaryHTML:    `<p>A journey across the void &amp; back.</p>`,
		StartNotesHTML: `<p>Enjoy this story!</p>`,
		EndNotesHTML:   `<p>Thanks for reading the finale.</p>`,
		ChapterIndex: []model.ChapterMeta{
			{Number: 1, ID: "101", Title: "First Light"},
			{Number: 2, ID: "102", Title: "Orbit"},
			{Number: 3, ID: "103", Title: "Reentry"},
		},
		Chapters: []model.Chapter{
			{Number: 1, ID: "101", Title: "First Light", ContentHTML: `<p>UNIQUE_CH1_CONTENT: Static on the radio.</p>`},
			{Number: 2, ID: "102", Title: "Orbit", ContentHTML: ch2Body},
			{Number: 3, ID: "103", Title: "Reentry", ContentHTML: `<p>UNIQUE_CH3_CONTENT: Clouds below.</p>`},
		},
		Images: images,
	}
}

func validateStrictXML(t *testing.T, name string, data []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("strict XML validation failed for %s: %v\ncontent:\n%s", name, err, string(data))
		}
	}
}

func TestEPUBFullAndPartial(t *testing.T) {
	tmp := t.TempDir()

	// Full with image.
	wFull := sampleWork(t, true)
	fullPath := filepath.Join(tmp, "full.epub")
	if err := WriteEPUB(wFull, model.ExportOptions{Format: model.FormatEPUB, AllChapters: true, IncludeImages: true}, fullPath); err != nil {
		t.Fatalf("WriteEPUB full failed: %v", err)
	}

	zr, err := zip.OpenReader(fullPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	if len(zr.File) == 0 || zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store {
		t.Fatalf("EPUB entry 0 must be uncompressed mimetype, got %+v", zr.File[0])
	}

	seen := make(map[string][]byte)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		seen[f.Name] = data
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".opf") ||
			strings.HasSuffix(f.Name, ".ncx") || strings.HasSuffix(f.Name, ".xhtml") {
			validateStrictXML(t, f.Name, data)
		}
	}

	if string(seen["mimetype"]) != "application/epub+zip" {
		t.Errorf("mimetype = %q", string(seen["mimetype"]))
	}
	if _, ok := seen["OEBPS/images/img_001.png"]; !ok {
		t.Errorf("expected embedded image in full EPUB")
	}

	// Partial (chapter 2 only) without images.
	wPart := sampleWork(t, false)
	wPart.Chapters = []model.Chapter{wPart.Chapters[1]}
	partPath := filepath.Join(tmp, "part.epub")
	if err := WriteEPUB(wPart, model.ExportOptions{
		Format:           model.FormatEPUB,
		AllChapters:      false,
		SelectedChapters: []int{2},
		IncludeImages:    false,
	}, partPath); err != nil {
		t.Fatalf("WriteEPUB partial failed: %v", err)
	}

	pzr, err := zip.OpenReader(partPath)
	if err != nil {
		t.Fatal(err)
	}
	defer pzr.Close()

	var names []string
	for _, f := range pzr.File {
		names = append(names, f.Name)
		if f.Name == "OEBPS/chapter_001.xhtml" || f.Name == "OEBPS/chapter_003.xhtml" {
			t.Errorf("excluded chapter present in partial EPUB: %s", f.Name)
		}
		if strings.HasPrefix(f.Name, "OEBPS/images/") {
			t.Errorf("image unexpectedly present in text-only EPUB: %s", f.Name)
		}
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "OEBPS/chapter_002.xhtml") {
		t.Errorf("expected chapter 2 in partial EPUB, got %s", joined)
	}
}

func TestAZW3ValidPalmDB(t *testing.T) {
	tmp := t.TempDir()
	w := sampleWork(t, true)
	out := filepath.Join(tmp, "book.azw3")

	if err := WriteAZW3(w, model.ExportOptions{Format: model.FormatAZW3, AllChapters: true, IncludeImages: true}, out); err != nil {
		t.Fatalf("WriteAZW3 failed: %v", err)
	}

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 78 {
		t.Fatalf("AZW3 too small: %d bytes", len(raw))
	}
	if magic := string(raw[60:68]); magic != "BOOKMOBI" {
		t.Fatalf("PDB magic = %q, want BOOKMOBI", magic)
	}

	db, err := pdb.ReadDatabase(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("pdb.ReadDatabase failed: %v", err)
	}
	var rec0 bytes.Buffer
	if err := db.Records[0].Write(&rec0); err != nil {
		t.Fatal(err)
	}
	r0 := rec0.Bytes()
	if string(r0[16:20]) != "MOBI" {
		t.Fatalf("MOBI magic missing in record 0")
	}
	fileVersion := binary.BigEndian.Uint32(r0[16+20 : 16+24])
	if fileVersion != 8 {
		t.Fatalf("AZW3 FileVersion = %d, want 8 (KF8)", fileVersion)
	}
	firstImg := binary.BigEndian.Uint32(r0[16+92 : 16+96])
	if firstImg == 0 || firstImg == 0xffffffff {
		t.Fatalf("expected valid FirstImageIndex for embedded image, got %d", firstImg)
	}
	if !bytes.Contains(raw, []byte("UNIQUE_CH2_CONTENT")) {
		t.Errorf("expected chapter 2 content in AZW3")
	}
}

func TestMOBIValidPalmDBAndPartial(t *testing.T) {
	tmp := t.TempDir()
	w := sampleWork(t, true)
	w.Chapters = []model.Chapter{w.Chapters[1]} // Chapter 2 only
	out := filepath.Join(tmp, "book.mobi")

	if err := WriteMOBI(w, model.ExportOptions{
		Format:           model.FormatMOBI,
		AllChapters:      false,
		SelectedChapters: []int{2},
		IncludeImages:    true,
	}, out); err != nil {
		t.Fatalf("WriteMOBI failed: %v", err)
	}

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if magic := string(raw[60:68]); magic != "BOOKMOBI" {
		t.Fatalf("PDB magic = %q, want BOOKMOBI", magic)
	}

	db, err := pdb.ReadDatabase(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("pdb.ReadDatabase failed: %v", err)
	}
	var rec0 bytes.Buffer
	if err := db.Records[0].Write(&rec0); err != nil {
		t.Fatal(err)
	}
	r0 := rec0.Bytes()
	textLen := binary.BigEndian.Uint32(r0[4:8])
	textCount := int(binary.BigEndian.Uint16(r0[8:10]))
	if string(r0[16:20]) != "MOBI" {
		t.Fatalf("MOBI magic missing in record 0")
	}
	fileVersion := binary.BigEndian.Uint32(r0[16+20 : 16+24])
	if fileVersion != 6 {
		t.Fatalf("MOBI FileVersion = %d, want 6", fileVersion)
	}

	var textBuf bytes.Buffer
	for i := 1; i <= textCount; i++ {
		if err := db.Records[i].Write(&textBuf); err != nil {
			t.Fatal(err)
		}
	}
	if uint32(textBuf.Len()) != textLen {
		t.Fatalf("concatenated text length = %d, header TextLength = %d", textBuf.Len(), textLen)
	}
	if !utf8.Valid(textBuf.Bytes()) {
		t.Fatalf("concatenated MOBI text is not valid UTF-8")
	}
	txt := textBuf.String()
	if !strings.Contains(txt, "UNIQUE_CH2_CONTENT") || !strings.Contains(txt, `recindex="00001"`) {
		t.Errorf("expected chapter 2 content and recindex image in MOBI")
	}
	if strings.Contains(txt, "UNIQUE_CH1_CONTENT") || strings.Contains(txt, "UNIQUE_CH3_CONTENT") {
		t.Errorf("excluded chapters leaked into partial MOBI")
	}
}

func TestHTMLStandaloneWithAndWithoutImages(t *testing.T) {
	tmp := t.TempDir()

	wImg := sampleWork(t, true)
	pImg := filepath.Join(tmp, "with_img.html")
	if err := WriteHTML(wImg, model.ExportOptions{Format: model.FormatHTML, AllChapters: true, IncludeImages: true}, pImg); err != nil {
		t.Fatal(err)
	}
	bImg, err := os.ReadFile(pImg)
	if err != nil {
		t.Fatal(err)
	}
	sImg := string(bImg)
	if !strings.Contains(sImg, "data:image/png;base64,") {
		t.Errorf("expected embedded base64 data URI in HTML output")
	}
	if !strings.Contains(sImg, `href="#ch-2"`) {
		t.Errorf("expected TOC link to chapter 2 in HTML output")
	}

	wNoImg := sampleWork(t, false)
	pNoImg := filepath.Join(tmp, "no_img.html")
	if err := WriteHTML(wNoImg, model.ExportOptions{Format: model.FormatHTML, AllChapters: true, IncludeImages: false}, pNoImg); err != nil {
		t.Fatal(err)
	}
	bNoImg, err := os.ReadFile(pNoImg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bNoImg), "<img") {
		t.Errorf("expected zero img tags when images disabled")
	}
}
