package parse

import (
	"encoding/json"
	"net/url"
	"strings"

	"lazuli-crawler/internal/model"
)

// SizeChartURL returns the size table API URL for one product.
func SizeChartURL(chartID, productNo string) string {
	return siteURL + "/size-chart/api/size-chart/" + url.PathEscape(chartID) +
		"?locale=ja_JP&productId=" + url.QueryEscape(productNo)
}

// ParseSizeChart reads the size table. One row per size.
func ParseSizeChart(data []byte, productNo string) ([]model.SizeRow, error) {
	var raw struct {
		Sections []struct {
			Name      string `json:"name"`
			Component struct {
				Table [][]string `json:"table"`
			} `json:"component"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	for _, sec := range raw.Sections {
		if !strings.Contains(sec.Name, "garment") || len(sec.Component.Table) < 2 {
			continue
		}
		table := sec.Component.Table
		header := table[0]
		var rows []model.SizeRow

		for col := 1; col < len(header); col++ {
			row := model.SizeRow{ProductNo: productNo, Size: strings.TrimSpace(header[col])}
			for _, tr := range table[1:] {
				if len(tr) == 0 || col >= len(tr) {
					continue
				}
				label := strings.TrimSpace(tr[0])
				value := strings.TrimSpace(tr[col])
				if label == "" || value == "" {
					continue
				}
				lower := strings.ToLower(label)
				switch {
				case strings.Contains(label, "胸囲") || strings.Contains(label, "チェスト") || strings.Contains(lower, "chest"):
					row.Chest = value
				case strings.Contains(label, "着丈") || strings.Contains(label, "バックレングス") || strings.Contains(lower, "back length"):
					row.BackLength = value
				default:
					if row.Extra == nil {
						row.Extra = map[string]string{}
					}
					row.Extra[label] = value
				}
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
	return nil, nil
}
