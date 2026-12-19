// Command crawler fetches adidas Japan men's products and writes CSV files.
//
// Example:
//
//	go run ./cmd/crawler -url https://shop.adidas.jp/men/ -limit 300 -out out
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"lazuli-crawler/internal/discover"
	"lazuli-crawler/internal/export"
	"lazuli-crawler/internal/fetch"
	"lazuli-crawler/internal/model"
	"lazuli-crawler/internal/parse"
)

const (
	browserProfile = ".browser-profile"
	maxReviews     = 30 // cap per product so a full run stays short
)

func main() {
	os.Exit(run())
}

func run() int {
	startURL := flag.String("url", "https://shop.adidas.jp/men/", "start (listing) page")
	limit := flag.Int("limit", 300, "max products")
	outDir := flag.String("out", "out", "folder for the CSV files")
	delay := flag.Duration("delay", 1500*time.Millisecond, "wait between requests")
	browserPath := flag.String("browser", "", "browser executable (default: auto)")
	flag.Parse()

	if strings.TrimSpace(*startURL) == "" {
		fmt.Fprintln(os.Stderr, "bad -url: must not be empty")
		return 1
	}
	if *limit < 1 {
		fmt.Fprintln(os.Stderr, "bad -limit: must be 1 or more")
		return 1
	}

	browser, err := fetch.NewBrowser(*browserPath, browserProfile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "start browser:", err)
		return 1
	}
	defer browser.Close()

	client := fetch.New(browser, *delay)

	fmt.Printf("discover: %s (limit %d)\n", *startURL, *limit)
	urls, err := discover.Discover(client, *startURL, *limit)
	if err != nil {
		fmt.Fprintln(os.Stderr, "discover:", err)
		if errors.Is(err, fetch.ErrBlocked) {
			return 2
		}
		return 1
	}
	fmt.Printf("discover: found %d product URLs\n", len(urls))
	if len(urls) == 0 {
		fmt.Fprintln(os.Stderr, "no products found")
		return 1
	}

	pages, failures, blocked := crawl(client, urls, *outDir)

	stats, err := export.WriteCSV(*outDir, pages)
	if err != nil {
		fmt.Fprintln(os.Stderr, "write CSV:", err)
		return 1
	}
	fmt.Printf("done: %d products, %d sizes, %d reviews, %d coordinates, %d failures\n",
		stats.Products, stats.Sizes, stats.Reviews, stats.Coordinates, failures)

	if blocked {
		fmt.Fprintln(os.Stderr, "stopped: the site kept blocking; saved the products read so far")
		return 2
	}
	if failures > 0 {
		return 1
	}
	return 0
}

// crawl visits every product URL and saves the CSV files every 5 products.
// After 2 blocked requests in a row it waits 3 minutes, then continues.
// After 2 such waits it stops.
func crawl(client *fetch.Client, urls []string, outDir string) ([]model.ProductPage, int, bool) {
	var pages []model.ProductPage
	failures := 0
	blockStreak := 0
	pauses := 0

	for i, url := range urls {
		no := productNoFromURL(url)
		fmt.Printf("[%d/%d] %s ... ", i+1, len(urls), no)

		page, err := crawlOne(client, url, no)
		if err != nil {
			fmt.Printf("failed: %v\n", err)
			failures++
			if !errors.Is(err, fetch.ErrBlocked) {
				blockStreak = 0
				continue
			}
			blockStreak++
			if blockStreak < 2 {
				continue
			}
			if pauses >= 2 {
				return pages, failures, true
			}
			pauses++
			blockStreak = 0
			fmt.Println("blocked: wait 3 minutes, then continue")
			time.Sleep(3 * time.Minute)
			continue
		}
		blockStreak = 0
		pages = append(pages, page)
		if len(pages)%5 == 0 {
			_, _ = export.WriteCSV(outDir, pages) // keep progress if the run stops
		}
		fmt.Printf("ok (%d sizes, %d reviews, %d coordinates)\n",
			len(page.Sizes), len(page.Reviews), len(page.Coordinates))
	}
	return pages, failures, false
}

func crawlOne(client *fetch.Client, url, no string) (model.ProductPage, error) {
	var lastErr error
	for attempt := 1; attempt <= 2; attempt++ {
		html, err := client.Get(url)
		if err != nil {
			return model.ProductPage{}, err
		}
		crawledAt := time.Now().UTC().Format(time.RFC3339)
		parsed, err := parse.ParsePage(html, url, no, crawledAt)
		if err != nil {
			lastErr = err
			continue
		}
		page := parsed.ProductPage
		page.Reviews = fetchReviews(client, parsed.ModelNumber, no)
		page.Sizes = fetchSizes(client, parsed.SizeChartID, no)
		return page, nil
	}
	return model.ProductPage{}, lastErr
}

// fetchReviews loads reviews for one model, up to maxReviews. Errors give no reviews.
func fetchReviews(client *fetch.Client, modelNumber, no string) []model.Review {
	if modelNumber == "" {
		return nil
	}
	var all []model.Review
	for offset := 0; offset < maxReviews; {
		data, err := client.GetAPI(parse.ReviewsURL(modelNumber, offset))
		if err != nil {
			break
		}
		batch, total, err := parse.ParseReviews(data, no, len(all)+1)
		if err != nil || len(batch) == 0 {
			break
		}
		all = append(all, batch...)
		offset += len(batch)
		if offset >= total || len(all) >= maxReviews {
			break
		}
	}
	if len(all) > maxReviews {
		all = all[:maxReviews]
	}
	return all
}

func fetchSizes(client *fetch.Client, chartID, no string) []model.SizeRow {
	if chartID == "" || strings.HasSuffix(chartID, "-NA") {
		return nil
	}
	data, err := client.GetAPI(parse.SizeChartURL(chartID, no))
	if err != nil {
		return nil
	}
	rows, err := parse.ParseSizeChart(data, no)
	if err != nil {
		return nil
	}
	return rows
}

func productNoFromURL(raw string) string {
	return strings.TrimSuffix(path.Base(raw), ".html")
}
