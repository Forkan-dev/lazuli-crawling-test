// Package parse turns adidas product data into model rows.
package parse

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"lazuli-crawler/internal/model"
)

const siteURL = "https://www.adidas.jp"

var nextDataRe = regexp.MustCompile(`(?s)<script id="__NEXT_DATA__"[^>]*>(.*?)</script>`)

// Page is the parse result for one product page.
type Page struct {
	ProductPage model.ProductPage
	ModelNumber string // used to load the reviews
	SizeChartID string // used to load the size table
}

// nextData is the JSON block that the page embeds with all its data.
type nextData struct {
	Props struct {
		PageProps struct {
			DehydratedState struct {
				Queries []struct {
					QueryKey []any `json:"queryKey"`
					State    struct {
						Data json.RawMessage `json:"data"`
					} `json:"state"`
				} `json:"queries"`
			} `json:"dehydratedState"`
		} `json:"pageProps"`
	} `json:"props"`
}

type productJSON struct {
	ID          string `json:"id"`
	ModelNumber string `json:"model_number"`
	Name        string `json:"name"`
	ViewList    []struct {
		ImageURL string `json:"image_url"`
	} `json:"view_list"`
	AttributeList struct {
		SizeChartID     string   `json:"size_chart_id"`
		ProductFeatures []string `json:"product_features"`
	} `json:"attribute_list"`
	BreadcrumbList []struct {
		Text string `json:"text"`
	} `json:"breadcrumb_list"`
	PricingInformation struct {
		CurrentPrice int `json:"currentPrice"`
	} `json:"pricing_information"`
	ProductDescription struct {
		Title    string   `json:"title"`
		Subtitle string   `json:"subtitle"`
		Text     string   `json:"text"`
		Usps     []string `json:"usps"`
	} `json:"product_description"`
	ProductLinkList []struct {
		Type               string `json:"type"`
		ProductID          string `json:"productId"`
		Name               string `json:"name"`
		URL                string `json:"url"`
		Image              string `json:"image"`
		PricingInformation struct {
			StandardPrice int `json:"standard_price"`
		} `json:"pricing_information"`
	} `json:"product_link_list"`
	VariationList []struct {
		Size string `json:"size"`
	} `json:"variation_list"`
}

type ratingsJSON struct {
	OverallRating            float64 `json:"overallRating"`
	ReviewCount              int     `json:"reviewCount"`
	RecommendationPercentage *int    `json:"recommendationPercentage"`
	SecondaryRatings         []struct {
		Name          string  `json:"name"`
		AverageRating float64 `json:"averageRating"`
	} `json:"secondaryRatings"`
}

// ParsePage reads the product data that the page HTML carries.
func ParsePage(html []byte, pageURL, productNo, crawledAt string) (Page, error) {
	var out Page

	m := nextDataRe.FindSubmatch(html)
	if m == nil {
		return out, errors.New("page data not found")
	}
	var data nextData
	if err := json.Unmarshal(m[1], &data); err != nil {
		return out, err
	}

	var product *productJSON
	var ratings, fallback *ratingsJSON

	for _, q := range data.Props.PageProps.DehydratedState.Queries {
		if len(q.QueryKey) == 0 || len(q.State.Data) == 0 {
			continue
		}
		key, _ := q.QueryKey[0].(string)

		if strings.HasPrefix(key, "/api/products/") {
			var p productJSON
			if json.Unmarshal(q.State.Data, &p) == nil {
				product = &p
			}
			continue
		}
		if key != "/api/ratings" {
			continue
		}
		var next ratingsJSON
		if json.Unmarshal(q.State.Data, &next) != nil {
			continue
		}
		// The "en" query has the full review summary; the "ja" one is partial.
		en := false
		if len(q.QueryKey) > 2 {
			loc, _ := q.QueryKey[2].(string)
			en = strings.Contains(loc, "includeLocales=en")
		}
		if en {
			ratings = &next
		} else if fallback == nil {
			fallback = &next
		}
	}
	if product == nil {
		return out, errors.New("product data not found")
	}
	if ratings == nil {
		ratings = fallback
	}

	out.ModelNumber = product.ModelNumber
	out.SizeChartID = product.AttributeList.SizeChartID
	var r ratingsJSON
	if ratings != nil {
		r = *ratings
	}
	out.ProductPage = buildPage(*product, r, ratings != nil, pageURL, productNo, crawledAt)
	return out, nil
}

// buildPage fills the model rows from the page JSON.
func buildPage(p productJSON, r ratingsJSON, hasRatings bool, pageURL, productNo, crawledAt string) model.ProductPage {
	var out model.ProductPage

	var images []string
	for _, v := range p.ViewList {
		images = append(images, v.ImageURL)
	}
	images = nonEmpty(images)

	var crumbs []string
	for _, b := range p.BreadcrumbList {
		crumbs = append(crumbs, b.Text)
	}
	crumbs = nonEmpty(crumbs)
	breadcrumbs := strings.Join(crumbs, " > ")
	if breadcrumbs != "" {
		breadcrumbs = "トップ > " + breadcrumbs
	}

	var sizes []string
	for _, v := range p.VariationList {
		sizes = append(sizes, v.Size)
	}
	sizes = nonEmpty(sizes)

	fitLabel, fitValue := sizeFit(r, hasRatings)
	features := nonEmpty(p.AttributeList.ProductFeatures)

	price := p.PricingInformation.CurrentPrice
	priceDisplay := ""
	if price > 0 {
		priceDisplay = "¥" + commaInt(price) + "(税込)"
	}
	mainImage := ""
	if len(images) > 0 {
		mainImage = images[0]
	}

	recRate := 0
	if hasRatings && r.RecommendationPercentage != nil {
		recRate = *r.RecommendationPercentage
	}

	out.Product = model.Product{
		URL:              pageURL,
		ProductNo:        productNo,
		Breadcrumbs:      breadcrumbs,
		Category:         strings.Join(crumbs, " > "),
		Name:             p.Name,
		Price:            price,
		PriceDisplay:     priceDisplay,
		AvailableSizes:   strings.Join(sizes, "|"),
		SizeFitLabel:     fitLabel,
		SizeFitValue:     fitValue,
		MainImageURL:     mainImage,
		ImageURLs:        strings.Join(images, "|"),
		DescriptionTitle: p.ProductDescription.Subtitle,
		DescriptionText:  p.ProductDescription.Text,
		DescriptionItems: strings.Join(p.ProductDescription.Usps, "|"),
		Features:         strings.Join(features, "|"),
		RatingAvg:        r.OverallRating,
		ReviewCount:      r.ReviewCount,
		RecommendedRate:  recRate,
		Keywords:         keywords(p.Name, crumbs, p.ProductDescription.Subtitle, p.ProductDescription.Usps, features),
		CrawledAt:        crawledAt,
	}

	for _, l := range p.ProductLinkList {
		if l.Type != "complete-the-look" {
			continue
		}
		out.Coordinates = append(out.Coordinates, model.Coordinate{
			ProductNo:      productNo,
			No:             len(out.Coordinates) + 1,
			Name:           l.Name,
			Price:          l.PricingInformation.StandardPrice,
			CoordProductNo: l.ProductID,
			ImageURL:       l.Image,
			URL:            absoluteURL(l.URL),
		})
	}

	return out
}

// sizeFit turns the review fit score into a label and a 1-5 value.
func sizeFit(r ratingsJSON, hasRatings bool) (string, int) {
	if !hasRatings {
		return "", 0
	}
	avg := 0.0
	for _, sr := range r.SecondaryRatings {
		if strings.EqualFold(sr.Name, "Fit") && sr.AverageRating > 0 {
			avg = sr.AverageRating
			break
		}
	}
	if avg == 0 {
		for _, sr := range r.SecondaryRatings {
			if strings.EqualFold(sr.Name, "Size") && sr.AverageRating > 0 {
				avg = sr.AverageRating
				break
			}
		}
	}
	if avg == 0 {
		return "", 0
	}
	value := int(math.Round(avg))
	if value < 1 {
		value = 1
	}
	if value > 5 {
		value = 5
	}
	switch {
	case value <= 2:
		return "小さめ", value
	case value == 3:
		return "適切", value
	default:
		return "大きめ", value
	}
}

// keywords builds the keyword cell: lower case terms, no duplicates, page order.
func keywords(name string, crumbs []string, descTitle string, items, features []string) string {
	sources := []string{name, strings.Join(crumbs, " "), descTitle}
	sources = append(sources, items...)
	sources = append(sources, features...)

	seen := map[string]bool{}
	var out []string
	for _, s := range sources {
		for _, term := range splitTerms(s) {
			term = strings.ToLower(term)
			if seen[term] || !hasLetterOrDigit(term) {
				continue
			}
			seen[term] = true
			out = append(out, term)
		}
	}
	return strings.Join(out, ",")
}

// splitTerms splits text on spaces and Japanese/ASCII punctuation.
func splitTerms(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("、。,.", r)
	})
}

func hasLetterOrDigit(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// nonEmpty removes empty strings and keeps the order.
func nonEmpty(items []string) []string {
	var out []string
	for _, s := range items {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// absoluteURL turns a site path into a full URL.
func absoluteURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "http") {
		return raw
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	return siteURL + raw
}

// commaInt formats an integer with thousands separators.
func commaInt(n int) string {
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	return string(out)
}
