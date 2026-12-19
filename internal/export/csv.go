// Package export writes the crawl data as CSV files.
package export

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"

	"lazuli-crawler/internal/model"
)

// Stats counts the rows written.
type Stats struct {
	Products    int
	Sizes       int
	Reviews     int
	Coordinates int
}

// WriteCSV writes the four CSV files to dir. Each file is UTF-8 with a BOM.
func WriteCSV(dir string, pages []model.ProductPage) (Stats, error) {
	var stats Stats
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return stats, err
	}

	products := [][]string{{
		"product_url", "product_no", "breadcrumbs", "category", "product_name", "price",
		"price_display", "available_sizes", "size_fit_label", "size_fit_value",
		"main_image_url", "image_urls", "description_title", "description_text",
		"description_items", "features", "rating_avg", "review_count",
		"recommended_rate", "keywords", "crawled_at",
	}}
	sizes := [][]string{{"product_no", "size", "chest_size", "back_length", "extra"}}
	reviews := [][]string{{
		"product_no", "review_no", "date", "rating", "title", "body", "reviewer_id",
		"recommended", "fit_rating", "length_rating", "material_rating",
		"comfort_rating", "reviewer_rank",
	}}
	coordinates := [][]string{{
		"product_no", "coord_no", "coord_name", "coord_price", "coord_product_no",
		"coord_image_url", "coord_url",
	}}

	for _, pg := range pages {
		p := pg.Product
		stats.Products++
		products = append(products, []string{
			p.URL, p.ProductNo, p.Breadcrumbs, p.Category, p.Name,
			optInt(p.Price), p.PriceDisplay, p.AvailableSizes,
			p.SizeFitLabel, optInt(p.SizeFitValue),
			p.MainImageURL, p.ImageURLs, p.DescriptionTitle, p.DescriptionText,
			p.DescriptionItems, p.Features,
			optFloat(p.RatingAvg), strconv.Itoa(p.ReviewCount), optInt(p.RecommendedRate),
			p.Keywords, p.CrawledAt,
		})

		for _, s := range pg.Sizes {
			stats.Sizes++
			extra := ""
			if len(s.Extra) > 0 {
				if b, err := json.Marshal(s.Extra); err == nil {
					extra = string(b)
				}
			}
			sizes = append(sizes, []string{s.ProductNo, s.Size, s.Chest, s.BackLength, extra})
		}

		for _, r := range pg.Reviews {
			stats.Reviews++
			reviews = append(reviews, []string{
				r.ProductNo, strconv.Itoa(r.No), r.Date, optInt(r.Rating), r.Title, r.Body,
				r.ReviewerID, strconv.FormatBool(r.Recommended),
				optInt(r.Fit), optInt(r.Length), optInt(r.Material), optInt(r.Comfort),
				r.ReviewerRank,
			})
		}

		for _, c := range pg.Coordinates {
			stats.Coordinates++
			coordinates = append(coordinates, []string{
				c.ProductNo, strconv.Itoa(c.No), c.Name, optInt(c.Price),
				c.CoordProductNo, c.ImageURL, c.URL,
			})
		}
	}

	files := []struct {
		name string
		rows [][]string
	}{
		{"products.csv", products},
		{"sizes.csv", sizes},
		{"reviews.csv", reviews},
		{"coordinates.csv", coordinates},
	}
	for _, f := range files {
		if err := writeFile(filepath.Join(dir, f.name), f.rows); err != nil {
			return stats, err
		}
	}
	return stats, nil
}

// writeFile writes rows as CSV with a UTF-8 BOM.
func writeFile(path string, rows [][]string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := f.WriteString("\ufeff"); err != nil {
		return err
	}
	w := csv.NewWriter(f)
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	return w.Error()
}

// optInt returns "" for 0 (missing value), else the number.
func optInt(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// optFloat returns "" for 0 (missing value), else the number with one decimal.
func optFloat(v float64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}
