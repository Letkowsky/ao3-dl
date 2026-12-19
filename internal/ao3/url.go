package ao3

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

const DefaultBaseURL = "https://archiveofourown.org"

var (
	numericIDRe     = regexp.MustCompile(`^\d+$`)
	workPathRe      = regexp.MustCompile(`/works/(\d+)`)
	downloadsPathRe = regexp.MustCompile(`/downloads/(\d+)/`)
	allowedAO3Hosts = map[string]struct{}{
		"archiveofourown.org":          {},
		"www.archiveofourown.org":      {},
		"ao3.org":                      {},
		"www.ao3.org":                  {},
		"download.archiveofourown.org": {},
	}
)

// ParseWorkURL validates an AO3 work URL (or bare numeric work ID) and returns
// its numeric work ID and canonical work URL.
func ParseWorkURL(raw string) (workID string, canonicalURL string, err error) {
	input := strings.TrimSpace(raw)
	if input == "" {
		return "", "", fmt.Errorf("work URL cannot be empty")
	}

	if numericIDRe.MatchString(input) {
		return input, fmt.Sprintf("%s/works/%s", DefaultBaseURL, input), nil
	}

	if !strings.Contains(input, "://") {
		input = "https://" + input
	}

	u, err := url.Parse(input)
	if err != nil {
		return "", "", fmt.Errorf("invalid URL %q: %w", raw, err)
	}

	host := strings.ToLower(u.Hostname())
	if _, ok := allowedAO3Hosts[host]; !ok {
		return "", "", fmt.Errorf("unsupported host %q (expected archiveofourown.org or ao3.org)", u.Hostname())
	}

	if m := workPathRe.FindStringSubmatch(u.Path); len(m) == 2 {
		return m[1], fmt.Sprintf("%s/works/%s", DefaultBaseURL, m[1]), nil
	}
	if m := downloadsPathRe.FindStringSubmatch(u.Path); len(m) == 2 {
		return m[1], fmt.Sprintf("%s/works/%s", DefaultBaseURL, m[1]), nil
	}

	if strings.Contains(u.Path, "/series/") {
		return "", "", fmt.Errorf("series URLs are not supported directly; please provide a specific /works/<id> link")
	}
	if strings.Contains(u.Path, "/users/") {
		return "", "", fmt.Errorf("user profile URLs are not supported directly; please provide a specific /works/<id> link")
	}
	return "", "", fmt.Errorf("could not find a work ID in URL %q (expected /works/<id>)", raw)
}
