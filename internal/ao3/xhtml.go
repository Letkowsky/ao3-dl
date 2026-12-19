package ao3

import (
	"bytes"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// ImageResolver decides whether to keep an inline image and optionally rewrites its src.
type ImageResolver func(src, alt string) (newSrc string, keep bool)

var droppedElements = map[string]bool{
	"script":   true,
	"style":    true,
	"iframe":   true,
	"object":   true,
	"embed":    true,
	"form":     true,
	"input":    true,
	"button":   true,
	"select":   true,
	"textarea": true,
	"noscript": true,
	"meta":     true,
	"link":     true,
}

var voidElements = map[string]bool{
	"area":   true,
	"base":   true,
	"br":     true,
	"col":    true,
	"embed":  true,
	"hr":     true,
	"img":    true,
	"input":  true,
	"link":   true,
	"meta":   true,
	"param":  true,
	"source": true,
	"track":  true,
	"wbr":    true,
}

// SanitizeXHTML parses an HTML5 fragment and serializes strict, well-formed XHTML
// safe for EPUB 3, AZW3/KF8, MOBI, and offline HTML outputs.
//
// Because x/net/html decodes HTML named entities (like &nbsp; or &mdash;) into
// UTF-8 runes, text nodes are re-escaped with XML-only entities (&amp;, &lt;, &gt;).
func SanitizeXHTML(fragment string, keepImages bool, resolveImg ImageResolver) string {
	trimmed := strings.TrimSpace(fragment)
	if trimmed == "" {
		return ""
	}

	ctxNode := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(trimmed), ctxNode)
	if err != nil {
		return EscapeXMLText(trimmed)
	}

	var buf bytes.Buffer
	for _, n := range nodes {
		writeSanitizedNode(&buf, n, keepImages, resolveImg)
	}
	return strings.TrimSpace(buf.String())
}

// ExtractImageURLs scans an HTML fragment and returns unique non-empty img src values in order.
func ExtractImageURLs(fragment string) []string {
	trimmed := strings.TrimSpace(fragment)
	if trimmed == "" {
		return nil
	}

	ctxNode := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(trimmed), ctxNode)
	if err != nil {
		return nil
	}

	seen := make(map[string]struct{})
	var out []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "img") {
			for _, a := range n.Attr {
				if strings.EqualFold(a.Key, "src") {
					src := strings.TrimSpace(a.Val)
					if src != "" {
						if _, ok := seen[src]; !ok {
							seen[src] = struct{}{}
							out = append(out, src)
						}
					}
					break
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	return out
}

func writeSanitizedNode(buf *bytes.Buffer, n *html.Node, keepImages bool, resolveImg ImageResolver) {
	switch n.Type {
	case html.TextNode:
		buf.WriteString(EscapeXMLText(n.Data))
	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if droppedElements[tag] {
			return
		}
		if hasCSSClass(n, "landmark") {
			return
		}

		if tag == "img" {
			if !keepImages {
				return
			}
			src, alt := getAttr(n, "src"), getAttr(n, "alt")
			src = strings.TrimSpace(src)
			if src == "" {
				return
			}
			newSrc := src
			keep := true
			if resolveImg != nil {
				newSrc, keep = resolveImg(src, alt)
			}
			if !keep {
				if strings.TrimSpace(alt) != "" {
					buf.WriteString("[Image: ")
					buf.WriteString(EscapeXMLText(strings.TrimSpace(alt)))
					buf.WriteString("]")
				}
				return
			}
			buf.WriteString(`<img src="`)
			buf.WriteString(EscapeXMLAttr(newSrc))
			buf.WriteString(`" alt="`)
			buf.WriteString(EscapeXMLAttr(alt))
			buf.WriteString(`"`)
			for _, a := range n.Attr {
				k := strings.ToLower(a.Key)
				if k == "title" || k == "width" || k == "height" {
					buf.WriteByte(' ')
					buf.WriteString(k)
					buf.WriteString(`="`)
					buf.WriteString(EscapeXMLAttr(a.Val))
					buf.WriteByte('"')
				}
			}
			buf.WriteString("/>")
			return
		}

		if !isValidXMLName(tag) {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				writeSanitizedNode(buf, c, keepImages, resolveImg)
			}
			return
		}

		buf.WriteByte('<')
		buf.WriteString(tag)
		seenAttr := make(map[string]bool)
		for _, a := range n.Attr {
			if a.Namespace != "" {
				continue
			}
			k := strings.ToLower(a.Key)
			if strings.HasPrefix(k, "on") || k == "srcdoc" || k == "data" && tag == "object" {
				continue
			}
			if !isValidXMLName(k) || seenAttr[k] {
				continue
			}
			// Guard against javascript: URIs in href.
			if k == "href" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.Val)), "javascript:") {
				continue
			}
			seenAttr[k] = true
			buf.WriteByte(' ')
			buf.WriteString(k)
			buf.WriteString(`="`)
			buf.WriteString(EscapeXMLAttr(a.Val))
			buf.WriteByte('"')
		}

		if voidElements[tag] {
			buf.WriteString("/>")
			return
		}

		buf.WriteByte('>')
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeSanitizedNode(buf, c, keepImages, resolveImg)
		}
		buf.WriteString("</")
		buf.WriteString(tag)
		buf.WriteByte('>')
	case html.DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeSanitizedNode(buf, c, keepImages, resolveImg)
		}
	default:
		// Skip comments and doctype declarations inside fragments.
	}
}

func hasCSSClass(n *html.Node, target string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, "class") {
			for _, cls := range strings.Fields(a.Val) {
				if cls == target {
					return true
				}
			}
		}
	}
	return false
}

func getAttr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

func isValidXMLName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return false
			}
		} else {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.' {
				return false
			}
		}
	}
	return true
}

// EscapeXMLText escapes &, <, and > for XML text nodes and strips illegal XML 1.0 control chars.
func EscapeXMLText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !isLegalXMLChar(r) {
			continue
		}
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// EscapeXMLAttr escapes &, <, >, and " for XML double-quoted attribute values.
func EscapeXMLAttr(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !isLegalXMLChar(r) {
			continue
		}
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isLegalXMLChar(r rune) bool {
	return r == 0x9 || r == 0xA || r == 0xD ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
}
