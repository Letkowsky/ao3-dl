package ao3

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/text/language"

	"github.com/letkowsky/ao3-dl/internal/model"
)

var (
	ErrAdultWarning   = errors.New("work requires adult content confirmation (view_adult=true)")
	ErrRestrictedWork = errors.New("work is restricted to logged-in AO3 users (provide a session cookie with --cookie)")
	ErrWorkNotFound   = errors.New("work not found or has been deleted")

	chapterIDAttrRe    = regexp.MustCompile(`^chapter-(\d+)$`)
	chapterHrefRe      = regexp.MustCompile(`/chapters/(\d+)`)
	chapterNumPrefixRe = regexp.MustCompile(`^\s*(\d+)\.\s*(.*)$`)
	chapterHeadingRe   = regexp.MustCompile(`(?i)^\s*chapter\s+\d+\s*(?::\s*(.*))?$`)
	statsWordsRe       = regexp.MustCompile(`(?i)words:\s*([\d,]+)`)
	statsDateRe        = regexp.MustCompile(`\b(\d{4}-\d{2}-\d{2})\b`)
	statsChaptersRe    = regexp.MustCompile(`(?i)chapters:\s*(\d+)\s*/`)
)

// ParseWorkPage parses an AO3 work/chapter HTML page (or AO3 native download HTML file)
// and returns the extracted Work metadata and any chapters present on the page.
func ParseWorkPage(r io.Reader, workID string) (*model.Work, map[int]model.Chapter, error) {
	doc, err := goquery.NewDocumentFromReader(r)
	if err != nil {
		return nil, nil, fmt.Errorf("parse AO3 HTML: %w", err)
	}

	if doc.Find("#workskin").Length() == 0 && doc.Find("#preface").Length() == 0 {
		if doc.Find(`a[href*="view_adult=true"]`).Length() > 0 || doc.Find("p.caution.notice").Length() > 0 {
			return nil, nil, ErrAdultWarning
		}
		if doc.Find("#new_user").Length() > 0 || doc.Find(`form[action*="users/login"]`).Length() > 0 ||
			strings.Contains(strings.ToLower(doc.Find(".flash").Text()), "restricted") {
			return nil, nil, ErrRestrictedWork
		}
		if strings.Contains(doc.Find("title").Text(), "Error 404") ||
			strings.Contains(strings.ToLower(doc.Find(".error-404").Text()), "couldn't find") {
			return nil, nil, ErrWorkNotFound
		}
		return nil, nil, fmt.Errorf("page does not appear to be a valid AO3 work (no #workskin or #preface found)")
	}

	work := &model.Work{
		ID:       workID,
		Language: "en",
	}
	if workID != "" {
		work.URL = fmt.Sprintf("%s/works/%s", DefaultBaseURL, workID)
	}

	// Detect AO3 native downloaded HTML format (#preface + #chapters > div.meta.group).
	if doc.Find("#workskin").Length() == 0 && doc.Find("#preface").Length() > 0 {
		return parseDownloadHTML(doc, work)
	}

	// Extract metadata block (dl.work.meta.group).
	meta := doc.Find("dl.work.meta.group").First()
	work.Rating = extractTags(meta.Find("dd.rating.tags a.tag"))
	work.Warnings = extractTags(meta.Find("dd.warning.tags a.tag"))
	work.Categories = extractTags(meta.Find("dd.category.tags a.tag"))
	work.Fandoms = extractTags(meta.Find("dd.fandom.tags a.tag"))
	work.Relationships = extractTags(meta.Find("dd.relationship.tags a.tag"))
	work.Characters = extractTags(meta.Find("dd.character.tags a.tag"))
	work.FreeformTags = extractTags(meta.Find("dd.freeform.tags a.tag"))

	if langAttr, ok := meta.Find("dd.language").Attr("lang"); ok && strings.TrimSpace(langAttr) != "" {
		work.Language = strings.TrimSpace(langAttr)
	}

	meta.Find("dd.series span.series, dd.series span.position").Each(func(_ int, s *goquery.Selection) {
		txt := cleanWhitespace(s.Text())
		if txt != "" {
			work.Series = append(work.Series, txt)
		}
	})
	if len(work.Series) == 0 {
		if txt := cleanWhitespace(meta.Find("dd.series").Text()); txt != "" {
			work.Series = append(work.Series, txt)
		}
	}

	stats := meta.Find("dd.stats")
	if w := cleanWhitespace(stats.Find("dd.words").Text()); w != "" {
		work.Words = w
	}
	if pub := cleanWhitespace(stats.Find("dd.published").Text()); pub != "" {
		if t, err := time.Parse("2006-01-02", pub); err == nil {
			work.PublishedDate = t
		}
	}
	if upd := cleanWhitespace(stats.Find("dd.status").Text()); upd != "" {
		if t, err := time.Parse("2006-01-02", upd); err == nil {
			work.UpdatedDate = t
		}
	}
	work.Stats = buildStatsLine(stats)

	// Extract Work Skin CSS if present.
	doc.Find("#work-skin style").Each(func(_ int, s *goquery.Selection) {
		css := strings.TrimSpace(s.Text())
		if css != "" {
			if work.WorkSkinCSS != "" {
				work.WorkSkinCSS += "\n"
			}
			work.WorkSkinCSS += css
		}
	})

	// Extract work preface.
	preface := doc.Find("#workskin > div.preface.group").First()
	work.Title = cleanWhitespace(preface.Find("h2.title.heading").First().Text())
	work.Authors = extractAuthors(preface.Find("h3.byline.heading").First())
	work.SummaryHTML = innerHTML(preface.Find(".summary.module blockquote.userstuff").First())
	work.StartNotesHTML = innerHTML(preface.Find(".notes.module blockquote.userstuff").First())

	// Extract work-level endnotes.
	work.EndNotesHTML = innerHTML(doc.Find(".afterword #work_endnotes blockquote.userstuff").First())

	// Extract fallback work ID from page links if not provided (e.g., --from-html).
	if work.ID == "" {
		if href, ok := doc.Find(`a[href*="/works/"]`).First().Attr("href"); ok {
			if m := workPathRe.FindStringSubmatch(href); len(m) == 2 {
				work.ID = m[1]
				work.URL = fmt.Sprintf("%s/works/%s", DefaultBaseURL, m[1])
			}
		}
	}

	// Extract chapter index from dropdown select#selected_id.
	doc.Find("select#selected_id option").Each(func(i int, opt *goquery.Selection) {
		val, _ := opt.Attr("value")
		rawTitle := cleanWhitespace(opt.Text())
		num := i + 1
		title := rawTitle
		if m := chapterNumPrefixRe.FindStringSubmatch(rawTitle); len(m) == 3 {
			if parsed, err := strconv.Atoi(m[1]); err == nil {
				num = parsed
			}
			title = cleanWhitespace(m[2])
		}
		work.ChapterIndex = append(work.ChapterIndex, model.ChapterMeta{
			Number: num,
			ID:     strings.TrimSpace(val),
			Title:  title,
		})
	})

	// Extract chapters present in #chapters.
	chapters := make(map[int]model.Chapter)
	chapterDivs := doc.Find("#chapters > div.chapter")
	if chapterDivs.Length() > 0 {
		chapterDivs.Each(func(i int, cd *goquery.Selection) {
			num := i + 1
			if idAttr, ok := cd.Attr("id"); ok {
				if m := chapterIDAttrRe.FindStringSubmatch(idAttr); len(m) == 2 {
					if parsed, err := strconv.Atoi(m[1]); err == nil {
						num = parsed
					}
				}
			}

			ch := model.Chapter{Number: num}
			chPreface := cd.Find("div.chapter.preface.group").First()
			titleEl := chPreface.Find("h3.title").First()
			if href, ok := titleEl.Find("a").First().Attr("href"); ok {
				if m := chapterHrefRe.FindStringSubmatch(href); len(m) == 2 {
					ch.ID = m[1]
				}
			}
			ch.Title = stripChapterPrefix(cleanWhitespace(titleEl.Text()))
			ch.Byline = cleanWhitespace(chPreface.Find("h4.heading.byline").First().Text())
			ch.SummaryHTML = innerHTML(chPreface.Find("#summary blockquote.userstuff").First())
			ch.StartNotesHTML = innerHTML(chPreface.Find("#notes blockquote.userstuff").First())

			bodySel := cd.Find("div.userstuff.module").First()
			if bodySel.Length() == 0 {
				bodySel = cd.Find("div.userstuff").First()
			}
			ch.ContentHTML = innerHTMLWithoutLandmarks(bodySel)
			ch.EndNotesHTML = innerHTML(cd.Find("div.end.notes.module blockquote.userstuff").First())

			chapters[num] = ch
		})
	} else if oneshot := doc.Find("#chapters > div.userstuff").First(); oneshot.Length() > 0 {
		chapters[1] = model.Chapter{
			Number:      1,
			Title:       work.Title,
			ContentHTML: innerHTMLWithoutLandmarks(oneshot),
		}
	}

	// Ensure chapter index reflects multi-chapter pages loaded directly (e.g. --from-html).
	if len(work.ChapterIndex) == 0 && len(chapters) > 0 {
		maxNum := 0
		for n := range chapters {
			if n > maxNum {
				maxNum = n
			}
		}
		for n := 1; n <= maxNum; n++ {
			ch := chapters[n]
			work.ChapterIndex = append(work.ChapterIndex, model.ChapterMeta{
				Number: n,
				ID:     ch.ID,
				Title:  ch.Title,
			})
		}
	}

	return work, chapters, nil
}

// ParseNavigatePage parses /works/{id}/navigate and returns full chapter titles & dates.
func ParseNavigatePage(r io.Reader) ([]model.ChapterMeta, error) {
	doc, err := goquery.NewDocumentFromReader(r)
	if err != nil {
		return nil, fmt.Errorf("parse AO3 navigate page: %w", err)
	}

	var index []model.ChapterMeta
	doc.Find("ol.chapter.index.group > li").Each(func(i int, li *goquery.Selection) {
		a := li.Find("a").First()
		href, _ := a.Attr("href")
		var chID string
		if m := chapterHrefRe.FindStringSubmatch(href); len(m) == 2 {
			chID = m[1]
		}
		rawTitle := cleanWhitespace(a.Text())
		num := i + 1
		title := rawTitle
		if m := chapterNumPrefixRe.FindStringSubmatch(rawTitle); len(m) == 3 {
			if parsed, err := strconv.Atoi(m[1]); err == nil {
				num = parsed
			}
			title = cleanWhitespace(m[2])
		}
		dateText := cleanWhitespace(li.Find("span.datetime").First().Text())
		dateText = strings.Trim(dateText, "()")
		index = append(index, model.ChapterMeta{
			Number:      num,
			ID:          chID,
			Title:       title,
			PublishDate: dateText,
		})
	})

	return index, nil
}

// parseDownloadHTML parses AO3's native barebones download HTML format (downloads/show.html.erb).
func parseDownloadHTML(doc *goquery.Document, work *model.Work) (*model.Work, map[int]model.Chapter, error) {
	preface := doc.Find("#preface").First()
	work.Title = cleanWhitespace(preface.Find("h1").First().Text())
	work.Authors = extractAuthors(preface.Find(".byline").First())

	if href, ok := preface.Find(`p.message a[href*="/works/"]`).First().Attr("href"); ok {
		if m := workPathRe.FindStringSubmatch(href); len(m) == 2 {
			if work.ID == "" {
				work.ID = m[1]
			}
			work.URL = fmt.Sprintf("%s/works/%s", DefaultBaseURL, m[1])
		}
	}

	preface.Find("dl.tags dt").Each(func(_ int, dt *goquery.Selection) {
		label := strings.ToLower(strings.TrimSuffix(cleanWhitespace(dt.Text()), ":"))
		dd := dt.NextFiltered("dd")
		if dd.Length() == 0 {
			return
		}
		tags := extractTags(dd.Find("a"))
		if len(tags) == 0 && label != "language" && label != "stats" {
			if raw := cleanWhitespace(dd.Text()); raw != "" {
				tags = []string{raw}
			}
		}
		switch {
		case strings.HasPrefix(label, "rating"):
			work.Rating = tags
		case strings.Contains(label, "warning"):
			work.Warnings = tags
		case strings.HasPrefix(label, "categor"):
			work.Categories = tags
		case strings.HasPrefix(label, "fandom"):
			work.Fandoms = tags
		case strings.HasPrefix(label, "relationship"):
			work.Relationships = tags
		case strings.HasPrefix(label, "character"):
			work.Characters = tags
		case strings.Contains(label, "additional tag"):
			work.FreeformTags = tags
		case strings.HasPrefix(label, "series"):
			if txt := cleanWhitespace(dd.Text()); txt != "" {
				work.Series = []string{txt}
			}
		case strings.HasPrefix(label, "language"):
			htmlLang, _ := doc.Find("html").Attr("lang")
			if norm := normalizeAO3Language(cleanWhitespace(dd.Text()), htmlLang); norm != "" {
				work.Language = norm
			}
		case strings.HasPrefix(label, "stats"):
			statsText := cleanWhitespace(dd.Text())
			work.Stats = statsText
			if m := statsWordsRe.FindStringSubmatch(statsText); len(m) == 2 {
				work.Words = m[1]
			}
			if dates := statsDateRe.FindAllString(statsText, -1); len(dates) > 0 {
				if t, err := time.Parse("2006-01-02", dates[0]); err == nil {
					work.PublishedDate = t
				}
				if len(dates) > 1 {
					if t, err := time.Parse("2006-01-02", dates[1]); err == nil {
						work.UpdatedDate = t
					}
				}
			}
		}
	})

	preface.Find("div.meta > p").Each(func(_ int, p *goquery.Selection) {
		lbl := strings.ToLower(cleanWhitespace(p.Text()))
		bq := p.NextFiltered("blockquote.userstuff")
		if bq.Length() == 0 {
			return
		}
		switch {
		case strings.HasPrefix(lbl, "summary"):
			work.SummaryHTML = innerHTML(bq)
		case strings.HasPrefix(lbl, "notes"):
			work.StartNotesHTML = innerHTML(bq)
		}
	})

	work.EndNotesHTML = innerHTML(doc.Find("#afterword #endnotes blockquote.userstuff").First())

	chapters := make(map[int]model.Chapter)
	metaGroups := doc.Find("#chapters > div.meta.group")
	if metaGroups.Length() > 0 {
		metaGroups.Each(func(i int, mg *goquery.Selection) {
			num := i + 1
			ch := model.Chapter{
				Number: num,
				Title:  stripChapterPrefix(cleanWhitespace(mg.Find("h2.heading").First().Text())),
				Byline: cleanWhitespace(mg.Find("p.byline").First().Text()),
			}
			mg.Find("p").Each(func(_ int, p *goquery.Selection) {
				lbl := strings.ToLower(cleanWhitespace(p.Text()))
				bq := p.NextFiltered("blockquote.userstuff")
				if bq.Length() == 0 {
					return
				}
				switch {
				case strings.HasPrefix(lbl, "chapter summary"):
					ch.SummaryHTML = innerHTML(bq)
				case strings.HasPrefix(lbl, "chapter notes"):
					ch.StartNotesHTML = innerHTML(bq)
				}
			})
			content := mg.NextFiltered("div.userstuff")
			ch.ContentHTML = innerHTMLWithoutLandmarks(content)
			if endDiv := content.NextFiltered("div.meta"); endDiv.Length() > 0 && !endDiv.HasClass("group") {
				ch.EndNotesHTML = innerHTML(endDiv.Find("blockquote.userstuff").First())
			}
			chapters[num] = ch
			work.ChapterIndex = append(work.ChapterIndex, model.ChapterMeta{
				Number: num,
				Title:  ch.Title,
			})
		})
	} else if oneshot := doc.Find("#chapters > div.userstuff").First(); oneshot.Length() > 0 {
		chapters[1] = model.Chapter{
			Number:      1,
			Title:       work.Title,
			ContentHTML: innerHTMLWithoutLandmarks(oneshot),
		}
		work.ChapterIndex = []model.ChapterMeta{{Number: 1, Title: work.Title}}
	}

	return work, chapters, nil
}

func normalizeAO3Language(rawText, htmlLang string) string {
	key := strings.ToLower(strings.TrimSpace(rawText))
	known := map[string]string{
		"english":              "en",
		"español":              "es",
		"français":             "fr",
		"deutsch":              "de",
		"italiano":             "it",
		"português brasileiro": "pt-BR",
		"português":            "pt",
		"русский":              "ru",
		"polski":               "pl",
		"日本語":                  "ja",
		"한국어":                  "ko",
		"中文-普通话 國語":            "zh",
		"中文":                   "zh",
		"українська":           "uk",
		"čeština":              "cs",
		"nederlands":           "nl",
		"svenska":              "sv",
	}
	if code, ok := known[key]; ok {
		return code
	}
	if rawText != "" && len(rawText) <= 10 && !strings.Contains(rawText, " ") {
		if tag, err := language.Parse(rawText); err == nil {
			return tag.String()
		}
	}
	if hl := strings.TrimSpace(htmlLang); hl != "" {
		if tag, err := language.Parse(hl); err == nil {
			return tag.String()
		}
	}
	return "en"
}

func extractTags(sel *goquery.Selection) []string {
	var tags []string
	sel.Each(func(_ int, s *goquery.Selection) {
		if t := cleanWhitespace(s.Text()); t != "" {
			tags = append(tags, t)
		}
	})
	return tags
}

func extractAuthors(byline *goquery.Selection) []string {
	var authors []string
	byline.Find(`a[rel="author"]`).Each(func(_ int, a *goquery.Selection) {
		if name := cleanWhitespace(a.Text()); name != "" {
			authors = append(authors, name)
		}
	})
	if len(authors) == 0 {
		raw := cleanWhitespace(byline.Text())
		raw = strings.TrimPrefix(raw, "by ")
		raw = strings.TrimPrefix(raw, "By ")
		if raw != "" {
			authors = append(authors, raw)
		} else {
			authors = append(authors, "Anonymous")
		}
	}
	return authors
}

func stripChapterPrefix(s string) string {
	if m := chapterHeadingRe.FindStringSubmatch(s); len(m) == 2 {
		return cleanWhitespace(m[1])
	}
	return s
}

func innerHTML(sel *goquery.Selection) string {
	if sel == nil || sel.Length() == 0 {
		return ""
	}
	h, err := sel.Html()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(h)
}

func innerHTMLWithoutLandmarks(sel *goquery.Selection) string {
	if sel == nil || sel.Length() == 0 {
		return ""
	}
	clone := sel.Clone()
	clone.Find(".landmark").Remove()
	h, err := clone.Html()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(h)
}

func buildStatsLine(stats *goquery.Selection) string {
	var parts []string
	if v := cleanWhitespace(stats.Find("dd.published").Text()); v != "" {
		parts = append(parts, "Published: "+v)
	}
	if v := cleanWhitespace(stats.Find("dd.status").Text()); v != "" {
		label := cleanWhitespace(stats.Find("dt.status").Text())
		if label == "" {
			label = "Updated:"
		}
		parts = append(parts, label+" "+v)
	}
	if v := cleanWhitespace(stats.Find("dd.words").Text()); v != "" {
		parts = append(parts, "Words: "+v)
	}
	if v := cleanWhitespace(stats.Find("dd.chapters").Text()); v != "" {
		parts = append(parts, "Chapters: "+v)
	}
	return strings.Join(parts, " | ")
}

func cleanWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// PostedChapterCount parses the posted chapter count from AO3's stats line when available.
func PostedChapterCount(stats string) int {
	if m := statsChaptersRe.FindStringSubmatch(stats); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
			return n
		}
	}
	return 0
}
