package youtube

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Statistics holds the public numbers of a video page. A value that YouTube does not show is nil.
type Statistics struct {
	LikeCount *int64 `json:"like_count"`
	// HypePoints only exists while a video takes part in the hype ranking.
	HypePoints *int64 `json:"hype_points"`
	// CommentCount and SubscriberCount are rounded by YouTube, such as 639K.
	CommentCount    *int64  `json:"comment_count"`
	SubscriberCount *int64  `json:"subscriber_count"`
	ViewerCount     *int64  `json:"viewer_count"`
	PublishedDate   *string `json:"published_date"`
}

var (
	countPattern = regexp.MustCompile(`(\d[\d.,]*)\s?([KMB]\b)?`)
	likePattern  = regexp.MustCompile(`along with ([\d,]+) other`)
	datePattern  = regexp.MustCompile(`[A-Z][a-z]{2} \d{1,2}, \d{4}`)
)

// count reads an English number such as 15,872,352 or 25.6M, and returns nil without one.
func count(value string) *int64 {
	match := countPattern.FindStringSubmatch(value)
	if match == nil {
		return nil
	}
	number, err := strconv.ParseFloat(strings.ReplaceAll(match[1], ",", ""), 64)
	if err != nil {
		return nil
	}
	result := int64(number*map[string]float64{"": 1, "K": 1e3, "M": 1e6, "B": 1e9}[match[2]] + 0.5)
	return &result
}

// Statistics requests the page data of a video in English, because its numbers and dates are texts.
func (a *API) Statistics(ctx context.Context, videoID string) (*Statistics, error) {
	app := a.clients.Catalog
	app.language = "en"
	var page any
	if err := a.post(ctx, app, Access{}, "next", map[string]any{"videoId": videoID, "contentCheckOk": true, "racyCheckOk": true}, &page); err != nil {
		return nil, err
	}
	return readStatistics(page), nil
}

// readStatistics reads the numbers of a video page.
func readStatistics(page any) *Statistics {
	first := func(node any, key string) any {
		if found := collect(node, key); len(found) > 0 {
			return found[0]
		}
		return nil
	}
	s := &Statistics{}
	primary := first(page, "videoPrimaryInfoRenderer")
	likes := first(primary, "segmentedLikeDislikeButtonViewModel")
	if s.LikeCount = count(text(dig(likes, "likeCountEntity", "likeCountIfIndifferentNumber"))); s.LikeCount == nil {
		for _, label := range collect(dig(likes, "likeButtonViewModel"), "accessibilityText") {
			if match := likePattern.FindStringSubmatch(text(label)); match != nil {
				s.LikeCount = count(match[1])
				break
			}
		}
	}
	if title := text(dig(primary, "superTitleLink")); strings.Contains(title, "hype point") {
		s.HypePoints = count(title)
	}
	if views := first(primary, "videoViewCountRenderer"); dig(views, "isLive") == true {
		s.ViewerCount = count(text(dig(views, "originalViewCount")))
	}
	if date, err := time.Parse("Jan 2, 2006", datePattern.FindString(text(dig(primary, "dateText")))); err == nil {
		published := date.Format(time.DateOnly)
		s.PublishedDate = &published
	}
	s.SubscriberCount = count(text(dig(first(page, "videoOwnerRenderer"), "subscriberCountText")))
	for _, header := range collect(page, "engagementPanelTitleHeaderRenderer") {
		if text(dig(header, "title")) == "Comments" {
			s.CommentCount = count(text(dig(header, "contextualInfo")))
		}
	}
	return s
}
