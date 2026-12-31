package engine

import "time"

// Timing is the duration of the stages of a download in milliseconds. The stages add up to the total.
type Timing struct {
	Search   int64 `json:"search_ms"`
	Waiting  int64 `json:"waiting_ms"`
	Access   int64 `json:"access_ms"`
	Download int64 `json:"download_ms"`
	Joining  int64 `json:"joining_ms"`
	Total    int64 `json:"total_ms"`
}

// finish sets the total. The time outside the other stages is the access: sessions, account, video data and subtitles.
func (t *Timing) finish(elapsed time.Duration) {
	t.Total = t.Search + elapsed.Milliseconds()
	t.Access = t.Total - t.Search - t.Waiting - t.Download - t.Joining
}
