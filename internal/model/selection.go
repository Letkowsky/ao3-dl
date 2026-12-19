package model

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ParseChapterSelection parses chapter expressions such as "all", "*", "1",
// "2-5", "4-", or "1, 3-5, 8" against totalChapters (1-based, inclusive).
// Returned chapter numbers are deduplicated and sorted ascending.
func ParseChapterSelection(expr string, totalChapters int) ([]int, error) {
	if totalChapters < 1 {
		return nil, fmt.Errorf("total chapters must be at least 1, got %d", totalChapters)
	}

	raw := strings.TrimSpace(strings.ToLower(expr))
	if raw == "" {
		return nil, fmt.Errorf("chapter selection cannot be empty (use \"all\" or e.g. \"1-5, 8\")")
	}

	if raw == "all" || raw == "*" {
		all := make([]int, totalChapters)
		for i := range all {
			all[i] = i + 1
		}
		return all, nil
	}

	// Normalize separators: allow commas and spaces between tokens.
	tokens := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == ';'
	})
	if len(tokens) == 0 {
		return nil, fmt.Errorf("no valid chapter numbers found in %q", expr)
	}

	seen := make(map[int]struct{})
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}

		if strings.Contains(tok, "-") {
			parts := strings.Split(tok, "-")
			if len(parts) != 2 {
				return nil, fmt.Errorf("invalid chapter range %q", tok)
			}
			startStr := strings.TrimSpace(parts[0])
			endStr := strings.TrimSpace(parts[1])

			if startStr == "" {
				return nil, fmt.Errorf("invalid chapter range %q (missing start chapter)", tok)
			}
			start, err := strconv.Atoi(startStr)
			if err != nil {
				return nil, fmt.Errorf("invalid chapter number %q in range %q", startStr, tok)
			}

			end := totalChapters
			if endStr != "" {
				end, err = strconv.Atoi(endStr)
				if err != nil {
					return nil, fmt.Errorf("invalid chapter number %q in range %q", endStr, tok)
				}
			}

			if start < 1 || start > totalChapters {
				return nil, fmt.Errorf("chapter %d is out of range (work has %d chapter(s))", start, totalChapters)
			}
			if end < 1 || end > totalChapters {
				return nil, fmt.Errorf("chapter %d is out of range (work has %d chapter(s))", end, totalChapters)
			}
			if start > end {
				return nil, fmt.Errorf("invalid chapter range %q (start %d > end %d)", tok, start, end)
			}

			for i := start; i <= end; i++ {
				seen[i] = struct{}{}
			}
			continue
		}

		n, err := strconv.Atoi(tok)
		if err != nil {
			return nil, fmt.Errorf("invalid chapter token %q (expected a number, range like 1-5, or \"all\")", tok)
		}
		if n < 1 || n > totalChapters {
			return nil, fmt.Errorf("chapter %d is out of range (work has %d chapter(s))", n, totalChapters)
		}
		seen[n] = struct{}{}
	}

	if len(seen) == 0 {
		return nil, fmt.Errorf("no chapters selected from %q", expr)
	}

	result := make([]int, 0, len(seen))
	for n := range seen {
		result = append(result, n)
	}
	sort.Ints(result)
	return result, nil
}

// FormatChapterRange formats a slice of chapter numbers compactly (e.g. "1-3, 5, 7-8").
func FormatChapterRange(chapters []int) string {
	if len(chapters) == 0 {
		return ""
	}
	sorted := make([]int, len(chapters))
	copy(sorted, chapters)
	sort.Ints(sorted)

	// Deduplicate in-place.
	uniq := sorted[:1]
	for _, n := range sorted[1:] {
		if n != uniq[len(uniq)-1] {
			uniq = append(uniq, n)
		}
	}

	var parts []string
	start := uniq[0]
	end := uniq[0]

	flush := func() {
		if start == end {
			parts = append(parts, strconv.Itoa(start))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", start, end))
		}
	}

	for _, n := range uniq[1:] {
		if n == end+1 {
			end = n
			continue
		}
		flush()
		start = n
		end = n
	}
	flush()
	return strings.Join(parts, ", ")
}
