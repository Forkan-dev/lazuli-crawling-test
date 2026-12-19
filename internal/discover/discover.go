// Package discover finds product URLs from an adidas JP men's listing page.
package discover

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"lazuli-crawler/internal/fetch"
)

const siteHost = "www.adidas.jp"

var (
	htmlCodeRe    = regexp.MustCompile(`/([A-Z0-9]{4,10})\.html$`)
	productCodeRe = regexp.MustCompile(`^/products/([A-Z0-9]{4,10})/?$`)
)

// Discover returns up to limit unique product URLs in page order.
func Discover(client *fetch.Client, startURL string, limit int) ([]string, error) {
	startURL = strings.TrimSpace(startURL)
	// shop.adidas.jp redirects to www.adidas.jp; use the final host direct.
	startURL = strings.Replace(startURL, "https://shop.adidas.jp", "https://www.adidas.jp", 1)

	queue := []string{startURL}
	visited := map[string]bool{}
	seen := map[string]bool{}
	var products []string

	for len(queue) > 0 && (limit <= 0 || len(products) < limit) {
		pageURL := queue[0]
		queue = queue[1:]
		if visited[pageURL] {
			continue
		}
		visited[pageURL] = true

		body, err := client.Get(pageURL)
		if err != nil {
			return products, fmt.Errorf("get %s: %w", pageURL, err)
		}

		isStart := pageURL == startURL
		links, err := parsePage(body, pageURL, isStart)
		if err != nil {
			return products, fmt.Errorf("parse %s: %w", pageURL, err)
		}

		for _, p := range links.products {
			if seen[p] {
				continue
			}
			seen[p] = true
			products = append(products, p)
			if limit > 0 && len(products) >= limit {
				return products, nil
			}
		}

		// Add pages at the end so the categories take turns.
		if links.next != "" && !visited[links.next] {
			queue = append(queue, links.next)
		}
		if isStart {
			for _, c := range links.menCategories {
				if !visited[c] {
					queue = append(queue, c)
				}
			}
		}
	}
	return products, nil
}

type pageLinks struct {
	products      []string
	next          string
	menCategories []string
}

func parsePage(body []byte, baseURL string, withCategories bool) (pageLinks, error) {
	var out pageLinks
	base, err := url.Parse(baseURL)
	if err != nil {
		return out, err
	}

	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			if err := z.Err(); err != io.EOF && err != nil {
				return out, err
			}
			return out, nil
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		if !hasAttr || string(name) != "a" {
			continue
		}

		var href, testID, disabled string
		for {
			k, v, more := z.TagAttr()
			switch string(k) {
			case "href":
				href = string(v)
			case "data-testid":
				testID = string(v)
			case "aria-disabled":
				disabled = string(v)
			}
			if !more {
				break
			}
		}
		if href == "" {
			continue
		}

		u, ok := resolve(base, href)
		if !ok {
			continue
		}

		if testID == "pagination-next-button" {
			if disabled != "true" && out.next == "" {
				out.next = u.String()
			}
			continue
		}

		if code := productCode(u.Path); code != "" {
			out.products = append(out.products, "https://"+siteHost+"/-/"+code+".html")
			continue
		}

		if withCategories && isMenListPath(u.Path) {
			out.menCategories = append(out.menCategories, u.String())
		}
	}
}

func resolve(base *url.URL, href string) (*url.URL, bool) {
	ref, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return nil, false
	}
	u := base.ResolveReference(ref)
	host := strings.ToLower(u.Hostname())
	if host != "adidas.jp" && host != "www.adidas.jp" && host != "shop.adidas.jp" {
		return nil, false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	u.Scheme = "https"
	u.Host = siteHost
	u.Fragment = ""
	return u, true
}

func productCode(path string) string {
	if strings.HasPrefix(path, "/go/") {
		return ""
	}
	if m := productCodeRe.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	if m := htmlCodeRe.FindStringSubmatch(path); m != nil {
		return m[1]
	}
	return ""
}

func isMenListPath(path string) bool {
	if path == "/men" || strings.HasPrefix(path, "/men/") {
		return true
	}
	return strings.Contains(path, "メンズ")
}
