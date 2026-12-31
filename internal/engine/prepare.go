package engine

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/Irithell/ytsabr/internal/config"
	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/media"
	"github.com/Irithell/ytsabr/internal/sabr"
	"github.com/Irithell/ytsabr/internal/session"
	"github.com/Irithell/ytsabr/internal/youtube"
)

const (
	// prepareCycles and prepareInterval define the use of new sessions. A blocked IPv4 address accepts a session after
	// 3 downloads with 5 minutes between them. Player requests without a download have no effect.
	prepareCycles   = 5
	prepareInterval = 5 * time.Minute
	// prepareVideo is a public video of 19 seconds and less than 1 MB.
	prepareVideo = "jNQXAC9IVRw"
)

// Prepare uses the saved sessions, and new ones up to the limit of the store, until YouTube accepts them over IPv4.
// Prepared sessions keep working when YouTube blocks the IPv6 address. It writes no media and ends early when nothing is needed.
func (e *Engine) Prepare(ctx context.Context) {
	if e.config.Account == config.AccountAlways || !e.dual {
		return
	}
	e.prepare(ctx, prepareInterval, func(visitor string) error {
		_, err := e.api.Player(ctx, youtube.Access{Visitor: visitor, IPv4: true}, prepareVideo)
		return err
	}, func(visitor string) error { return e.play(ctx, visitor) })
}

// prepare is Prepare with an explicit interval, check over IPv4 and use over IPv6.
func (e *Engine) prepare(ctx context.Context, interval time.Duration, check, use func(visitor string) error) {
	for range prepareCycles {
		// Other operations also save sessions, so every cycle reads the store.
		var sessions []string
		for len(sessions) < session.Limit {
			visitor, err := e.sessions.Take(sessions)
			if err == nil && visitor == "" {
				visitor, err = e.visitor(ctx)
			}
			if err != nil {
				break
			}
			sessions = append(sessions, visitor)
		}
		accepted := 0
		for _, visitor := range sessions {
			if check(visitor) == nil {
				accepted++
				continue
			}
			switch err := use(visitor); {
			case err == nil:
				e.sessions.Keep(visitor)
			case errors.Is(err, errors.SessionRejected):
				e.sessions.Discard(visitor)
			}
		}
		if accepted == session.Limit {
			return
		}
		select {
		case <-time.After(interval):
		case <-ctx.Done():
			return
		}
	}
}

// play downloads the preparation video without writing it.
func (e *Engine) play(ctx context.Context, visitor string) error {
	player, err := e.api.Player(ctx, youtube.Access{Visitor: visitor}, prepareVideo)
	if err != nil {
		return err
	}
	selection, err := media.Choose(player.Formats, media.Preferences{MaxHeight: 240, VideoCodecs: []string{"h264", "vp9", "av1"}, AudioCodecs: []string{"aac", "opus"}, Container: "auto"})
	if err != nil {
		return err
	}
	source, err := player.Source(ctx)
	if err != nil {
		return err
	}
	return sabr.Download(ctx, sabr.Options{
		HTTP: http.DefaultClient, Client: player.Client, VideoID: prepareVideo, Source: source, Reload: player.Reload,
		Video: &sabr.Track{Format: selection.Video.Stream(), Output: io.Discard}, Audio: sabr.Track{Format: selection.Audio.Stream(), Output: io.Discard},
	})
}
