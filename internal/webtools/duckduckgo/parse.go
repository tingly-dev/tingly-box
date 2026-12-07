package duckduckgo

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// The parser relies on a handful of class names only, so a markup change
// breaks it loudly (Page with neither results nor NoResults) rather than
// silently. Fixtures in testdata/ pin each shape.
const (
	classResult  = "result"          // one result block (div.result)
	classAd      = "result--ad"      // sponsored result block
	classTitle   = "result__a"       // the title link
	classSnippet = "result__snippet" // the snippet
	classNone    = "no-results"      // "No results." notice
	classAnomaly = "anomaly-modal"   // bot-check dialog (prefix of its classes)
	idChallenge  = "challenge-form"  // bot-check form
)

// Result is one organic search result.
type Result struct {
	Title   string
	URL     string
	Snippet string
}

// Page is what a DuckDuckGo HTML response holds.
type Page struct {
	Results []Result
	// NoResults is DuckDuckGo's own "No results." notice.
	NoResults bool
	// Blocked is the bot-check page served instead of results.
	Blocked bool
}

// Parse reads a DuckDuckGo HTML results page. Ads and results whose link
// cannot be resolved to an http(s) URL are skipped.
func Parse(body []byte) (Page, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return Page{}, fmt.Errorf("failed to parse DuckDuckGo page: %w", err)
	}
	var page Page
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			classes := strings.Fields(attr(n, "class"))
			if attr(n, "id") == idChallenge || hasPrefix(classes, classAnomaly) {
				page.Blocked = true
			}
			if has(classes, classNone) {
				page.NoResults = true
			}
			// The block is still walked: the "No results." notice sits inside one.
			if n.Data == "div" && has(classes, classResult) && !has(classes, classAd) {
				if r, ok := parseResult(n); ok {
					page.Results = append(page.Results, r)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return page, nil
}

func parseResult(block *html.Node) (Result, bool) {
	title := find(block, classTitle)
	if title == nil {
		return Result{}, false
	}
	link, ok := resolveURL(attr(title, "href"))
	if !ok {
		return Result{}, false
	}
	r := Result{Title: text(title), URL: link}
	if r.Title == "" {
		return Result{}, false
	}
	if s := find(block, classSnippet); s != nil {
		r.Snippet = text(s)
	}
	return r, true
}

// resolveURL turns a result href into the target URL: DuckDuckGo wraps it as
// //duckduckgo.com/l/?uddg=<target>&rut=…, and ad links go through /y.js.
func resolveURL(href string) (string, bool) {
	href = strings.TrimSpace(href)
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return "", false
	}
	if u.Host == "" || strings.HasSuffix(u.Host, "duckduckgo.com") {
		switch {
		case u.Path == "/l/" || u.Path == "/l":
			// Query().Get already percent-decodes; decoding again would corrupt
			// targets that contain escaped characters.
			target := u.Query().Get("uddg")
			if target == "" {
				return "", false
			}
			return resolveURL(target)
		default:
			// /y.js ads and any other DuckDuckGo-internal link.
			return "", false
		}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	return u.String(), true
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func has(classes []string, want string) bool {
	for _, c := range classes {
		if c == want {
			return true
		}
	}
	return false
}

func hasPrefix(classes []string, prefix string) bool {
	for _, c := range classes {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// find returns the first element under n carrying class.
func find(n *html.Node, class string) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && has(strings.Fields(attr(c, "class")), class) {
			return c
		}
		if f := find(c, class); f != nil {
			return f
		}
	}
	return nil
}

// text is n's visible text with whitespace collapsed.
func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}
