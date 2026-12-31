package youtube

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Irithell/ytsabr/internal/errors"
)

const (
	// Search filters of the web application.
	videoFilter    = "EgIQAQ=="
	playlistFilter = "EgIQAw=="
	// maxEmptyPages ends a search in which consecutive pages have no accepted video.
	maxEmptyPages = 5
)

// Playlist describes a playlist. Search results have no videos.
type Playlist struct {
	ID        string  `json:"id"`
	URL       string  `json:"url"`
	Title     string  `json:"title"`
	Author    string  `json:"author"`
	Thumbnail string  `json:"thumbnail"`
	Videos    []Video `json:"videos,omitzero"`
}

var (
	notDigit        = regexp.MustCompile(`\D`)
	videoPattern    = regexp.MustCompile(`^[\w-]{11}$`)
	playlistPattern = regexp.MustCompile(`^(PL|UU|OL|RD|FL|LL|WL)[\w-]*$`)
)

// VideoURL returns the address of a video.
func VideoURL(id string) string { return origin + "/watch?v=" + id }

// ParseTarget reads a video or playlist from an identifier or an address. One of the results is empty.
// An address with both, such as a video opened from a playlist, is a video.
func ParseTarget(target string) (videoID, playlistID string, err error) {
	target = strings.TrimSpace(target)
	switch {
	case target == "":
		return "", "", errors.New(errors.InvalidRequest, "target is empty")
	case videoPattern.MatchString(target):
		return target, "", nil
	case playlistPattern.MatchString(target):
		return "", target, nil
	}
	if !strings.Contains(target, "://") {
		target = "https://" + target
	}
	invalid := errors.New(errors.InvalidRequest, "target is not a YouTube video or playlist")
	address, err := url.Parse(target)
	if err != nil {
		return "", "", invalid
	}
	host, query := address.Hostname(), address.Query()
	segments := strings.Split(strings.Trim(address.Path, "/"), "/")
	switch {
	case host == "youtu.be":
		videoID = segments[0]
	case host != "youtube.com" && !strings.HasSuffix(host, ".youtube.com") && host != "www.youtube-nocookie.com":
		return "", "", invalid
	case query.Get("v") != "":
		videoID = query.Get("v")
	case len(segments) == 2 && slices.Contains([]string{"shorts", "live", "embed", "v"}, segments[0]):
		videoID = segments[1]
	default:
		playlistID = query.Get("list")
	}
	if videoPattern.MatchString(videoID) || playlistPattern.MatchString(playlistID) {
		return videoID, playlistID, nil
	}
	return "", "", invalid
}

// SearchVideos returns the first videos of a search that a function accepts.
func (a *API) SearchVideos(ctx context.Context, query string, limit int, accept func(Video) bool) ([]Video, error) {
	videos, empty := []Video{}, 0
	err := a.pages(ctx, "search", map[string]any{"query": query, "params": videoFilter}, func(page any) bool {
		before := len(videos)
		for _, node := range collect(page, "videoRenderer") {
			id, duration := text(dig(node, "videoId")), text(dig(node, "lengthText"))
			if id == "" || len(videos) == limit {
				continue
			}
			video := Video{
				ID: id, URL: VideoURL(id), Title: text(dig(node, "title")), Author: text(dig(node, "ownerText")),
				DurationSeconds: seconds(duration), Thumbnail: lastURL(dig(node, "thumbnail", "thumbnails")),
				IsLive: duration == "" && slices.ContainsFunc(collect(node, "metadataBadgeRenderer"), func(badge any) bool {
					return text(dig(badge, "style")) == "BADGE_STYLE_TYPE_LIVE_NOW"
				}),
				PublishedText: text(dig(node, "publishedTimeText")),
			}
			// The number is complete in every language, and only the separators change. A live stream has viewers instead.
			if views, err := strconv.ParseInt(notDigit.ReplaceAllString(text(dig(node, "viewCountText")), ""), 10, 64); err == nil && !video.IsLive {
				video.ViewCount = &views
			}
			if accept(video) {
				videos = append(videos, video)
			}
		}
		if empty++; len(videos) > before {
			empty = 0
		}
		return len(videos) < limit && empty < maxEmptyPages
	})
	return videos, err
}

// SearchPlaylists returns the first playlists of a search.
func (a *API) SearchPlaylists(ctx context.Context, query string, limit int) ([]Playlist, error) {
	playlists := []Playlist{}
	err := a.pages(ctx, "search", map[string]any{"query": query, "params": playlistFilter}, func(page any) bool {
		for _, node := range collect(page, "lockupViewModel") {
			if text(dig(node, "contentType")) != "LOCKUP_CONTENT_TYPE_PLAYLIST" || len(playlists) == limit {
				continue
			}
			id := text(dig(node, "contentId"))
			title, author, thumbnail := lockup(node)
			playlists = append(playlists, Playlist{ID: id, URL: playlistURL(id), Title: title, Author: author, Thumbnail: thumbnail})
		}
		return len(playlists) < limit
	})
	return playlists, err
}

// playlistURL returns the address of a playlist.
func playlistURL(id string) string { return origin + "/playlist?list=" + id }

// ReadPlaylist returns a playlist with its first videos.
func (a *API) ReadPlaylist(ctx context.Context, id string, limit int) (*Playlist, error) {
	if id == "WL" || id == "LL" {
		return nil, errors.New(errors.PlaylistUnavailable, "playlist %s is private to each account", id)
	}
	playlist := &Playlist{ID: id, URL: playlistURL(id), Videos: []Video{}}
	var unavailable error
	err := a.pages(ctx, "browse", map[string]any{"browseId": "VL" + id}, func(page any) bool {
		for _, alert := range collect(dig(page, "alerts"), "alertRenderer") {
			if text(dig(alert, "type")) == "ERROR" {
				unavailable = errors.New(errors.PlaylistUnavailable, "%s", text(dig(alert, "text")))
				return false
			}
		}
		if title := text(dig(page, "metadata", "playlistMetadataRenderer", "title")); title != "" {
			playlist.Title = title
		}
		if owners := collect(page, "videoOwnerRenderer"); len(owners) > 0 {
			playlist.Author = text(dig(owners[0], "title"))
		}
		for _, node := range collect(page, "lockupViewModel") {
			if text(dig(node, "contentType")) != "LOCKUP_CONTENT_TYPE_VIDEO" || len(playlist.Videos) == limit {
				continue
			}
			videoID := text(dig(node, "contentId"))
			title, author, thumbnail := lockup(node)
			video := Video{ID: videoID, URL: VideoURL(videoID), Title: title, Author: author, Thumbnail: thumbnail}
			for _, badge := range collect(dig(node, "contentImage"), "thumbnailBadgeViewModel") {
				video.DurationSeconds = max(video.DurationSeconds, seconds(text(dig(badge, "text"))))
				video.IsLive = video.IsLive || text(dig(badge, "badgeStyle")) == "THUMBNAIL_OVERLAY_BADGE_STYLE_LIVE"
			}
			playlist.Videos = append(playlist.Videos, video)
		}
		for _, node := range collect(page, "shortsLockupViewModel") {
			videoID := text(dig(node, "onTap", "innertubeCommand", "reelWatchEndpoint", "videoId"))
			if videoID == "" || len(playlist.Videos) == limit {
				continue
			}
			playlist.Videos = append(playlist.Videos, Video{
				ID: videoID, URL: VideoURL(videoID), Title: text(dig(node, "overlayMetadata", "primaryText")), Author: playlist.Author,
				Thumbnail: lastURL(dig(node, "thumbnailViewModel", "thumbnailViewModel", "image", "sources")),
			})
		}
		return len(playlist.Videos) < limit
	})
	switch {
	case unavailable != nil:
		return nil, unavailable
	case err != nil:
		return nil, err
	case playlist.Title == "" && len(playlist.Videos) == 0:
		return nil, errors.New(errors.ResponseInvalid, "playlist has no content")
	}
	if len(playlist.Videos) > 0 {
		playlist.Thumbnail = playlist.Videos[0].Thumbnail
	}
	return playlist, nil
}

// pages requests a list and its continuations while the visitor of each page returns true.
func (a *API) pages(ctx context.Context, endpoint string, body map[string]any, visit func(page any) bool) error {
	seen := map[string]bool{}
	for {
		var page any
		if err := a.post(ctx, a.clients.Catalog, Access{}, endpoint, body, &page); err != nil {
			return err
		}
		if !visit(page) {
			return nil
		}
		token := ""
		for _, command := range collect(page, "continuationCommand") {
			for _, value := range collect(command, "token") {
				token = text(value)
			}
		}
		if token == "" || seen[token] {
			return nil
		}
		seen[token] = true
		body = map[string]any{"continuation": token}
	}
}

// lockup returns the title, author and thumbnail of a list item.
func lockup(node any) (title, author, thumbnail string) {
	metadata := dig(node, "metadata", "lockupMetadataViewModel")
	parts := dig(metadata, "metadata", "contentMetadataViewModel", "metadataRows", 0, "metadataParts", 0, "text")
	if images := collect(dig(node, "contentImage"), "thumbnailViewModel"); len(images) > 0 {
		thumbnail = lastURL(dig(images[0], "image", "sources"))
	}
	return text(dig(metadata, "title")), text(parts), thumbnail
}
