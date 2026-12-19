package model

// Product is one row of products.csv.
type Product struct {
	URL              string
	ProductNo        string
	Breadcrumbs      string // levels joined with " > "
	Category         string
	Name             string
	Price            int
	PriceDisplay     string
	AvailableSizes   string // joined with "|"
	SizeFitLabel     string
	SizeFitValue     int
	MainImageURL     string
	ImageURLs        string // joined with "|"
	DescriptionTitle string
	DescriptionText  string
	DescriptionItems string // joined with "|"
	Features         string // joined with "|"
	RatingAvg        float64
	ReviewCount      int
	RecommendedRate  int
	Keywords         string // comma separated
	CrawledAt        string // RFC 3339
}

// SizeRow is one row of sizes.csv: the size table, one size per row.
type SizeRow struct {
	ProductNo  string
	Size       string
	Chest      string
	BackLength string
	Extra      map[string]string // any extra measurement rows
}

// Review is one row of reviews.csv.
type Review struct {
	ProductNo    string
	No           int
	Date         string
	Rating       int
	Title        string
	Body         string
	ReviewerID   string
	Recommended  bool
	Fit          int
	Length       int
	Material     int
	Comfort      int
	ReviewerRank string
}

// Coordinate is one row of coordinates.csv.
type Coordinate struct {
	ProductNo      string
	No             int
	Name           string
	Price          int
	CoordProductNo string
	ImageURL       string
	URL            string
}

// ProductPage is all data for one product.
type ProductPage struct {
	Product     Product
	Sizes       []SizeRow
	Reviews     []Review
	Coordinates []Coordinate
}
