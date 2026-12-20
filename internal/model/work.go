package model

import (
	"fmt"
	"image"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Format represents a supported ebook export format.
type Format string

const (
	FormatEPUB Format = "epub"
	FormatAZW3 Format = "azw3"
	FormatMOBI Format = "mobi"
	FormatHTML Format = "html"
)

// AllFormats returns supported formats in display order.
func AllFormats() []Format {
	return []Format{FormatEPUB, FormatAZW3, FormatMOBI, FormatHTML}
}

// ParseFormat parses a user-supplied format string (case-insensitive, optional leading dot).
func ParseFormat(s string) (Format, error) {
	cleaned := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), ".")))
	switch Format(cleaned) {
	case FormatEPUB:
		return FormatEPUB, nil
	case FormatAZW3:
		return FormatAZW3, nil
	case FormatMOBI:
		return FormatMOBI, nil
	case FormatHTML:
		return FormatHTML, nil
	default:
		return "", fmt.Errorf("unsupported format %q (expected one of: epub, azw3, mobi, html)", s)
	}
}

// Work holds format-agnostic metadata and content for an AO3 work.
type Work struct {
	ID             string
	URL            string
	Title          string
	Authors        []string
	Language       string
	Rating         []string
	Warnings       []string
	Categories     []string
	Fandoms        []string
	Relationships  []string
	Characters     []string
	FreeformTags   []string
	Series         []string
	Stats          string
	Words          string
	PublishedDate  time.Time
	UpdatedDate    time.Time
	SummaryHTML    string
	StartNotesHTML string
	EndNotesHTML   string
	WorkSkinCSS    string
	ChapterIndex   []ChapterMeta
	Chapters       []Chapter
	Images         []*EmbeddedImage
}

// TotalChapters returns the known total number of posted chapters (at least 1).
func (w *Work) TotalChapters() int {
	if len(w.ChapterIndex) > 0 {
		return len(w.ChapterIndex)
	}
	if len(w.Chapters) > 0 {
		return len(w.Chapters)
	}
	return 1
}

// ChapterMeta holds summary info for a chapter in the navigation index.
type ChapterMeta struct {
	Number      int    // 1-based position
	ID          string // AO3 chapter ID (empty for unchaptered oneshot)
	Title       string
	PublishDate string
}

// DisplayTitle formats a chapter title nicely without duplicating chapter numbers.
func (c ChapterMeta) DisplayTitle() string {
	if c.Title == "" {
		return fmt.Sprintf("Chapter %d", c.Number)
	}
	return fmt.Sprintf("Chapter %d: %s", c.Number, c.Title)
}

// Chapter holds the parsed HTML content and notes of a single chapter.
type Chapter struct {
	Number         int
	ID             string
	Title          string
	Byline         string
	SummaryHTML    string
	StartNotesHTML string
	ContentHTML    string
	EndNotesHTML   string
}

// EmbeddedImage represents an inline image fetched or extracted for embedding.
type EmbeddedImage struct {
	ID          string
	OriginalURL string
	Filename    string
	MediaType   string
	Data        []byte
	Decoded     image.Image
}

// ExportOptions controls how a Work is written to an ebook format.
type ExportOptions struct {
	Format           Format
	SelectedChapters []int
	AllChapters      bool
	IncludeImages    bool
	IncludeWorkSkin  bool
	OutputPath       string
}

var (
	unsafeFilenameChars = regexp.MustCompile(`[\\/:*?"<>|]+`)
	multiSpaceRe        = regexp.MustCompile(`\s+`)
)

// SanitizeFilename strips unsafe filesystem characters and collapses whitespace.
func SanitizeFilename(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	out := unsafeFilenameChars.ReplaceAllString(b.String(), " ")
	out = multiSpaceRe.ReplaceAllString(out, " ")
	out = strings.Trim(out, " .")
	if len([]rune(out)) > 120 {
		out = strings.Trim(string([]rune(out)[:120]), " .")
	}
	return out
}

// DefaultOutputFilename builds a descriptive, filesystem-safe output filename.
func DefaultOutputFilename(w *Work, opts ExportOptions) string {
	title := SanitizeFilename(w.Title)
	if title == "" {
		if w.ID != "" {
			title = "AO3_Work_" + w.ID
		} else {
			title = "AO3_Work"
		}
	}

	name := title
	if len(w.Authors) > 0 {
		author := SanitizeFilename(w.Authors[0])
		if author != "" {
			name += " - " + author
		}
	}

	if !opts.AllChapters && w.TotalChapters() > 1 && len(opts.SelectedChapters) > 0 {
		rng := SanitizeFilename(FormatChapterRange(opts.SelectedChapters))
		if rng != "" {
			name += " (Ch " + rng + ")"
		}
	}

	ext := string(opts.Format)
	if ext == "" {
		ext = string(FormatEPUB)
	}
	return filepath.Clean(name + "." + ext)
}

// MatureOrSensitiveReasons inspects the work's AO3 Rating and Archive Warnings
// and returns human-readable labels for any tags indicating mature, explicit,
// unrated, or sensitive content. An empty slice means the work is rated for
// General or Teen audiences with no sensitive Archive Warnings.
func (w *Work) MatureOrSensitiveReasons() []string {
	if w == nil {
		return nil
	}
	var reasons []string
	for _, r := range w.Rating {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" {
			continue
		}
		switch strings.ToLower(trimmed) {
		case "general audiences", "teen and up audiences":
			// Non-adult AO3 ratings.
		default:
			reasons = append(reasons, "Rating: "+trimmed)
		}
	}
	for _, warn := range w.Warnings {
		trimmed := strings.TrimSpace(warn)
		if trimmed == "" {
			continue
		}
		switch strings.ToLower(trimmed) {
		case "no archive warnings apply", "none":
			// Explicitly marked free of AO3's sensitive archive warnings.
		default:
			reasons = append(reasons, "Archive Warning: "+trimmed)
		}
	}
	return reasons
}

// HasMatureOrSensitiveContent reports whether the work carries a mature/adult/unrated
// rating or any sensitive AO3 Archive Warning.
func (w *Work) HasMatureOrSensitiveContent() bool {
	return len(w.MatureOrSensitiveReasons()) > 0
}
