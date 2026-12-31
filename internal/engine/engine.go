// Package engine runs the operations of the commands and of the worker.
package engine

import (
	"context"
	"path/filepath"
	"slices"
	"sync/atomic"

	"github.com/Irithell/ytsabr/internal/config"
	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/media"
	"github.com/Irithell/ytsabr/internal/session"
	"github.com/Irithell/ytsabr/internal/youtube"
)

// maxSessions is the number of anonymous sessions tried for one operation.
const maxSessions = 5

// Engine runs operations with shared sessions, connections and limits.
type Engine struct {
	config   *config.Config
	api      *youtube.API
	sessions *session.Store
	slots    chan struct{}
	visitor  func(context.Context) (string, error)
	// dual reports a second address family, and useIPv4 is the family that worked last.
	dual    bool
	useIPv4 atomic.Bool
}

// New prepares an engine. It reads the cookies and the saved sessions and sends no request.
func New(c *config.Config) (*Engine, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	sessions, err := session.Open(filepath.Join(c.CacheDir, "sessions.json"))
	if err != nil {
		return nil, err
	}
	var account *youtube.Account
	if c.Cookies != "" && c.Account != config.AccountNever {
		if account, err = youtube.LoadAccount(c.Cookies); err != nil {
			return nil, err
		}
	}
	clients, err := youtube.LoadClients(c.Clients)
	if err != nil {
		return nil, err
	}
	api := youtube.New(clients, c.Language, c.Region, c.CacheDir, account)
	return &Engine{config: c, api: api, sessions: sessions, slots: make(chan struct{}, c.Concurrency), visitor: api.NewVisitor, dual: youtube.HasIPv6()}, nil
}

// API returns the client used for searches and playlists.
func (e *Engine) API() *youtube.API { return e.api }

// accountErrors lists the anonymous failures that an account can solve. YouTube answers a retired client with a failed request.
var accountErrors = []errors.Code{errors.AgeRestricted, errors.PrivateVideo, errors.LoginRequired, errors.SessionRejected, errors.NotPlayable, errors.RequestFailed}

// withAccess runs an operation with anonymous sessions and, by policy, with the account.
func (e *Engine) withAccess(ctx context.Context, operation func(youtube.Access) error) error {
	var anonymous error
	if e.config.Account != config.AccountAlways {
		anonymous = e.withSession(ctx, operation)
		if anonymous == nil || !e.api.HasAccount() || !slices.Contains(accountErrors, errors.From(anonymous).Code) {
			return anonymous
		}
	}
	access, err := e.api.AccountAccess(ctx)
	if err != nil {
		return err
	}
	err = operation(access)
	if anonymous != nil && errors.Is(err, errors.VideoUnavailable) {
		// The account client hides the reason, such as a private video.
		return anonymous
	}
	return err
}

// withSession runs an operation with saved sessions and then with new ones.
// A rejected session is discarded. A blocked session is kept: YouTube limits each address separately, so the session
// is tried once over the other address family, and then only saved sessions replace it.
func (e *Engine) withSession(ctx context.Context, operation func(youtube.Access) error) error {
	var tried []string
	for {
		visitor, err := e.sessions.Take(tried)
		if err != nil {
			return err
		}
		saved := visitor != ""
		if !saved {
			if visitor, err = e.visitor(ctx); err != nil {
				return err
			}
		}
		tried = append(tried, visitor)
		ipv4 := e.useIPv4.Load()
		err = operation(youtube.Access{Visitor: visitor, IPv4: ipv4})
		if errors.Is(err, errors.LoginRequired) && saved && e.dual {
			if err = operation(youtube.Access{Visitor: visitor, IPv4: !ipv4}); err == nil {
				e.useIPv4.Store(!ipv4)
			}
		}
		switch {
		case err == nil:
			return e.sessions.Keep(visitor)
		case errors.Is(err, errors.SessionRejected):
			if err := e.sessions.Discard(visitor); err != nil {
				return err
			}
		case errors.Is(err, errors.LoginRequired) && saved:
			next, takeErr := e.sessions.Take(tried)
			if takeErr != nil {
				return takeErr
			}
			if next == "" {
				return err
			}
		default:
			return err
		}
		if len(tried) == maxSessions {
			return err
		}
	}
}

// FormatInfo describes one format in the output.
type FormatInfo struct {
	Itag      int    `json:"itag"`
	Type      string `json:"type"`
	Codec     string `json:"codec"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	FPS       int    `json:"fps,omitempty"`
	HDR       bool   `json:"hdr,omitempty"`
	Channels  int    `json:"channels,omitempty"`
	Language  string `json:"language,omitempty"`
	Original  bool   `json:"original,omitempty"`
	DRC       bool   `json:"drc,omitempty"`
	Bitrate   int    `json:"bitrate"`
	SizeBytes int64  `json:"size_bytes"`
}

// describe converts a format to its output form.
func describe(format youtube.Format) FormatInfo {
	kind, codec := format.Kind()
	info := FormatInfo{Itag: format.Itag, Type: kind, Codec: codec, Bitrate: format.Bitrate, SizeBytes: format.ContentLength}
	if kind == "video" {
		info.Width, info.Height, info.FPS, info.HDR = format.Width, format.Height, format.FPS, format.IsHDR()
		return info
	}
	info.Language, info.Original = format.Language()
	info.Channels, info.DRC = format.AudioChannels, format.IsDrc
	return info
}

// Info is the description of a video and of everything it offers.
type Info struct {
	youtube.Video
	youtube.Details
	youtube.Statistics
	Formats        []FormatInfo       `json:"formats"`
	AudioLanguages []string           `json:"audio_languages"`
	Subtitles      []youtube.Subtitle `json:"subtitles"`
	UsedAccount    bool               `json:"used_account"`
}

// Info returns the description of a video.
func (e *Engine) Info(ctx context.Context, videoID string) (*Info, error) {
	statistics := make(chan *youtube.Statistics, 1)
	go func() {
		// The video is still described when only its numbers fail.
		found, err := e.api.Statistics(ctx, videoID)
		if err != nil {
			found = &youtube.Statistics{}
		}
		statistics <- found
	}()
	var info *Info
	err := e.withAccess(ctx, func(access youtube.Access) error {
		player, err := e.api.Player(ctx, access, videoID)
		if err != nil {
			return err
		}
		info = &Info{Video: player.Video, Details: player.Details, Formats: []FormatInfo{}, AudioLanguages: []string{}, Subtitles: player.Subtitles, UsedAccount: access.Account}
		if info.Subtitles == nil {
			info.Subtitles = []youtube.Subtitle{}
		}
		for _, format := range player.Formats {
			described := describe(format)
			info.Formats = append(info.Formats, described)
			if described.Language != "" && !slices.Contains(info.AudioLanguages, described.Language) {
				info.AudioLanguages = append(info.AudioLanguages, described.Language)
			}
		}
		slices.Sort(info.AudioLanguages)
		return nil
	})
	if err != nil {
		return nil, err
	}
	info.Statistics = *<-statistics
	return info, nil
}

// SubtitleOptions selects subtitle tracks.
type SubtitleOptions struct {
	Languages []string
	Automatic bool
	Format    string
}

// Validate checks values that do not depend on a video.
func (o SubtitleOptions) Validate() error {
	if o.Format != "srt" && o.Format != "vtt" {
		return errors.New(errors.InvalidRequest, "subtitle format %q is unknown", o.Format)
	}
	return nil
}

// choose returns the wanted tracks. An uploaded track replaces the automatic one of the same language.
func (o SubtitleOptions) choose(available []youtube.Subtitle) ([]youtube.Subtitle, error) {
	var chosen []youtube.Subtitle
	add := func(wanted string, automatic bool) (found bool) {
		for _, subtitle := range available {
			if subtitle.Automatic != automatic || wanted != "all" && !media.MatchLanguage(wanted, subtitle.Language) {
				continue
			}
			found = true
			if !slices.ContainsFunc(chosen, func(other youtube.Subtitle) bool { return other.Language == subtitle.Language }) {
				chosen = append(chosen, subtitle)
			}
		}
		return found
	}
	for _, wanted := range o.Languages {
		found := add(wanted, false)
		if o.Automatic && (!found || wanted == "all") {
			found = add(wanted, true) || found
		}
		if found {
			continue
		}
		switch {
		case len(available) == 0:
			return nil, errors.New(errors.SubtitleNotFound, "video has no subtitles")
		case wanted == "all":
			return nil, errors.New(errors.SubtitleNotFound, "video has only automatic subtitles")
		case add(wanted, true):
			return nil, errors.New(errors.SubtitleNotFound, "subtitle %s is only automatic", wanted)
		}
		return nil, errors.New(errors.SubtitleNotFound, "subtitle %s is not available", wanted)
	}
	return chosen, nil
}
