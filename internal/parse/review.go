package parse

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"lazuli-crawler/internal/model"
)

// ReviewsURL returns the reviews API URL for one model, starting at offset.
func ReviewsURL(modelNumber string, offset int) string {
	return siteURL + "/api/models/" + url.PathEscape(modelNumber) +
		"/reviews?limit=10&offset=" + strconv.Itoa(offset) +
		"&sort=newest&ratings=&includeLocales=en*&bazaarVoiceLocale=ja_JP"
}

type reviewsJSON struct {
	Total   int          `json:"totalResults"`
	Reviews []reviewJSON `json:"reviews"`
}

type reviewJSON struct {
	ID              string           `json:"id"`
	UserNickname    string           `json:"userNickname"`
	Title           string           `json:"title"`
	FormattedDate   string           `json:"formattedDate"`
	SubmissionTime  string           `json:"submissionTime"`
	Text            string           `json:"text"`
	IsRecommended   bool             `json:"isRecommended"`
	Rating          int              `json:"rating"`
	Badges          []string         `json:"badges"`
	CustomQuestions []map[string]any `json:"customQuestions"`
}

// ParseReviews reads one reviews API response. startNo is the number of the first row.
func ParseReviews(data []byte, productNo string, startNo int) ([]model.Review, int, error) {
	var raw reviewsJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, 0, err
	}

	out := make([]model.Review, 0, len(raw.Reviews))
	for i, r := range raw.Reviews {
		rev := model.Review{
			ProductNo:    productNo,
			No:           startNo + i,
			Date:         r.FormattedDate,
			Rating:       r.Rating,
			Title:        r.Title,
			Body:         r.Text,
			ReviewerID:   r.UserNickname,
			Recommended:  r.IsRecommended,
			ReviewerRank: reviewerRank(r.Badges),
		}
		if rev.Date == "" && len(r.SubmissionTime) >= 10 {
			rev.Date = r.SubmissionTime[:10]
		}
		rev.Fit, rev.Length, rev.Material, rev.Comfort = customRatings(r.CustomQuestions)
		out = append(out, rev)
	}
	return out, raw.Total, nil
}

// reviewerRank returns the reviewer badge such as "top50", or "".
func reviewerRank(badges []string) string {
	for _, b := range badges {
		if strings.HasPrefix(strings.ToLower(b), "top") {
			return b
		}
	}
	return ""
}

// customRatings reads the per-item bars: fit, length, material, comfort (1-5).
func customRatings(questions []map[string]any) (fit, length, material, comfort int) {
	for _, q := range questions {
		label := strings.ToLower(firstString(q, "label", "name"))
		value := firstNumber(q, "rating", "value")
		if value == 0 {
			continue
		}
		switch {
		case strings.Contains(label, "フィット") || strings.Contains(label, "fit"):
			fit = value
		case strings.Contains(label, "丈") || strings.Contains(label, "長さ") || strings.Contains(label, "length"):
			length = value
		case strings.Contains(label, "素材") || strings.Contains(label, "material") || strings.Contains(label, "質") || strings.Contains(label, "quality"):
			material = value
		case strings.Contains(label, "着心地") || strings.Contains(label, "comfort"):
			comfort = value
		}
	}
	return
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func firstNumber(m map[string]any, keys ...string) int {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return int(v)
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return n
			}
		}
	}
	return 0
}
