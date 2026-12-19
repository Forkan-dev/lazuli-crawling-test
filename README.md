# adidas Japan men's product crawler

Visits the adidas Japan men's section, reads each product page, and writes
four CSV files. It saves no HTML files.

## How to run

1. Install Go 1.22 or newer.
2. Install Google Chrome, Chromium or Microsoft Edge.
3. Run:

```sh
go run ./cmd/crawler -url https://shop.adidas.jp/men/ -limit 300 -out out
```

The program finds the browser by itself. If not, give the path:

```sh
go run ./cmd/crawler -browser "/path/to/chrome" -limit 300 -out out
```

You can also set the `CHROME_PATH` environment variable.
It works on Windows, macOS and Linux.

### Flags

| Flag | Default | Meaning |
|------|---------|---------|
| `-url` | `https://shop.adidas.jp/men/` | Start page |
| `-limit` | `300` | Max products |
| `-out` | `out` | Folder for the CSV files |
| `-delay` | `1500ms` | Wait between page loads |
| `-browser` | auto | Browser path |

Exit codes: `0` full run, `1` bad flags or some product failed, `2` site kept
blocking.

## Why a browser, not an HTTP client

A normal HTTP request (`curl` or Go `http.Client`) to the site gets a `403`
block page. The site has bot protection (Akamai WAF). It checks the browser,
not only the headers. Extra headers, cookies and retries do not help this site.

So the crawler uses a real browser tab instead:

- It starts Chrome and controls one tab with the DevTools protocol.
- The first page is opened by normal navigation. The site's own check runs
  and passes.
- On a new browser profile the site shows a challenge page for about 8 seconds.
  It reloads by itself. The program waits for the real page.
- Later pages and the site's JSON APIs are loaded with `fetch()` from inside
  the same tab, so the tab cookies are used. The page body stays in memory;
  nothing is saved to disk.
- On a block page, it retries by navigation. If the site keeps blocking, it
  waits 3 minutes and continues. After 2 such waits it stops with exit code 2.

## Method

1. Open the men's start page in the browser tab.
2. Collect product links from the men's category pages, including the "next"
   pages. Take pages from each category in turn.
3. Open each product page and read the data from the page itself:
   name, price, breadcrumb, category, images, sizes, description, features,
   keywords, ratings and linked coordinates.
4. Read the size table and reviews from the site APIs in the same tab.
5. Write the CSV files: `products.csv`, `sizes.csv`, `reviews.csv`,
   `coordinates.csv`. All have a UTF-8 BOM, so Excel opens them directly.
   `product_no` joins the files.

Missing data stays empty, never a fake `0`.

## Keyword rule

Take terms from the product name, breadcrumb/category, description title,
itemized description and feature names. Split on spaces and `、`, `。`, `,`,
`.`. Make them lower-case, remove duplicates and empty terms, keep page order,
and join with `,` in one cell.

## Notes

- A full `-limit 300` run takes about 15–20 minutes.
- CSV files are also saved every 5 products, so a stopped run keeps progress.
- Shoes have no measurement table on the site (`size-chart-NA`), so they have
  no size rows.
- `size_fit_label` (`小さめ` / `適切` / `大きめ`) and `size_fit_value` (1–5)
  come from the review fit score, rounded.
- The reviews API gives at most 10 reviews per request, so the program stops
  at 30 reviews per product.
- `features` lists the feature names. The page gives names only.
