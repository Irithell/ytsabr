package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Irithell/ytsabr/internal/config"
	"github.com/Irithell/ytsabr/internal/engine"
	"github.com/Irithell/ytsabr/internal/errors"
)

const (
	// maxLine limits the size of one request.
	maxLine = 1 << 20
	// maxQueries is the number of simultaneous requests that are not downloads.
	maxQueries = 16
)

// request is one line of the standard input. Only the fields of its operation are used.
type request struct {
	ID              json.RawMessage `json:"id"`
	Op              string          `json:"op"`
	Target          string          `json:"target"`
	Query           string          `json:"query"`
	Playlists       bool            `json:"playlists"`
	Limit           *int            `json:"limit"`
	MaxDuration     int             `json:"max_duration_seconds"`
	AudioOnly       bool            `json:"audio_only"`
	MaxHeight       *int            `json:"max_height"`
	VideoCodecs     []string        `json:"video_codecs"`
	AudioCodecs     []string        `json:"audio_codecs"`
	VideoItag       int             `json:"video_itag"`
	AudioItag       int             `json:"audio_itag"`
	AudioLanguage   string          `json:"audio_language"`
	Container       string          `json:"container"`
	Subtitles       []string        `json:"subtitles"`
	AutoSubtitles   bool            `json:"auto_subtitles"`
	SubtitleFormat  string          `json:"subtitle_format"`
	EmbedSubtitles  bool            `json:"embed_subtitles"`
	OutputDirectory string          `json:"output_dir"`
	Name            string          `json:"name"`
	Overwrite       bool            `json:"overwrite"`
	Reuse           bool            `json:"reuse"`
	Inline          bool            `json:"inline"`
	Progress        bool            `json:"progress"`
	RequestID       json.RawMessage `json:"request_id"`
	searchTime      time.Duration
	report          func(videoID string, progress engine.Progress)
}

// event is an output line of a request that is still running.
type event struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Event  string          `json:"event"`
	Target string          `json:"target"`
	Data   any             `json:"data"`
}

// readRequest decodes one line. A field that does not exist is an error, because ignoring it would hide a wrong name.
// The identifier is returned with the error when it was read.
func readRequest(line []byte) (r request, err error) {
	if !json.Valid(line) {
		return r, errors.New(errors.InvalidRequest, "request is not valid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.DisallowUnknownFields()
	err = decoder.Decode(&r)
	var mismatch *json.UnmarshalTypeError
	switch {
	case err == nil:
		return r, nil
	case stderrors.As(err, &mismatch) && mismatch.Field == "":
		return r, errors.New(errors.InvalidRequest, "request is not a JSON object")
	case stderrors.As(err, &mismatch):
		return r, errors.New(errors.InvalidRequest, "field %s does not accept a value of type %s", mismatch.Field, mismatch.Value)
	}
	return r, errors.New(errors.InvalidRequest, "%s", strings.TrimPrefix(err.Error(), "json: "))
}

// options returns the options of one download of a request. Missing fields keep the defaults of the command line.
func (r request) options(videoID string) engine.DownloadOptions {
	o := defaults()
	o.AudioOnly, o.VideoItag, o.AudioItag, o.Preferences.Language = r.AudioOnly, r.VideoItag, r.AudioItag, r.AudioLanguage
	o.Subtitles.Languages, o.Subtitles.Automatic, o.Embed, o.Overwrite = r.Subtitles, r.AutoSubtitles, r.EmbedSubtitles, r.Overwrite
	o.Reuse, o.InMemory = r.Reuse, r.Inline
	o.MaxDuration, o.SearchTime = r.MaxDuration, r.searchTime
	if r.report != nil {
		o.Progress = func(progress engine.Progress) { r.report(videoID, progress) }
	}
	if r.MaxHeight != nil {
		o.MaxHeight = *r.MaxHeight
	}
	if r.VideoCodecs != nil {
		o.VideoCodecs = r.VideoCodecs
	}
	if r.AudioCodecs != nil {
		o.AudioCodecs = r.AudioCodecs
	}
	for _, field := range []struct {
		value  string
		target *string
	}{{r.Container, &o.Container}, {r.SubtitleFormat, &o.Subtitles.Format}, {r.OutputDirectory, &o.Directory}, {r.Name, &o.Name}} {
		if field.value != "" {
			*field.target = field.value
		}
	}
	return o
}

// handle runs one request. Its context ends when the request is canceled.
func handle(ctx context.Context, e *engine.Engine, r request) (any, error) {
	limit := 10
	if r.Limit != nil {
		limit = *r.Limit
	}
	if limit < 1 {
		return nil, errors.New(errors.InvalidRequest, "limit is not positive")
	}
	if r.MaxDuration < 0 {
		return nil, errors.New(errors.InvalidRequest, "max duration is negative")
	}
	switch r.Op {
	case "":
		return nil, errors.New(errors.InvalidRequest, "op is empty")
	case "ping":
		return map[string]bool{"pong": true}, nil
	case "version":
		return thisBuild(), nil
	case "search":
		return search(ctx, e, r.Query, r.Playlists, limit, r.MaxDuration)
	case "playlist":
		return playlist(ctx, e, r.Target, limit)
	case "info":
		return info(ctx, e, r.Target)
	case "download", "subtitles":
		if r.Query != "" {
			return fetchFound(ctx, e, r)
		}
		videoID, err := videoTarget(r.Target)
		if err != nil {
			return nil, err
		}
		return fetch(ctx, e, r.Op, videoID, r.options(videoID))
	}
	return nil, errors.New(errors.InvalidRequest, "op %q is unknown", r.Op)
}

// fetchFound downloads the first video of a search, or a list with the first videos when the request has a limit.
func fetchFound(ctx context.Context, e *engine.Engine, r request) (any, error) {
	if r.Target != "" {
		return nil, errors.New(errors.InvalidRequest, "target and query are exclusive")
	}
	count := 1
	if r.Limit != nil {
		count = *r.Limit
	}
	started := time.Now()
	videos, err := firstVideos(ctx, e, r.Query, count, r.MaxDuration)
	r.searchTime = time.Since(started)
	if err != nil {
		return nil, err
	}
	if r.Limit == nil {
		return fetch(ctx, e, r.Op, videos[0], r.options(videos[0]))
	}
	results := make([]response, len(videos))
	var group sync.WaitGroup
	for index, videoID := range videos {
		group.Go(func() {
			results[index] = answer(fetch(ctx, e, r.Op, videoID, r.options(videoID)))
			results[index].Target = videoID
		})
	}
	group.Wait()
	// A canceled request has one answer, not a list of canceled downloads.
	return results, ctx.Err()
}

// requests holds the running and waiting requests of a worker.
type requests struct {
	mutex   sync.Mutex
	cancels map[*request]context.CancelCauseFunc
}

// start registers a request. The returned function removes it.
func (a *requests) start(ctx context.Context, r *request) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.cancels == nil {
		a.cancels = map[*request]context.CancelCauseFunc{}
	}
	a.cancels[r] = cancel
	return ctx, func() {
		a.mutex.Lock()
		defer a.mutex.Unlock()
		delete(a.cancels, r)
		cancel(nil)
	}
}

// cancel stops every request with an identifier and reports whether there was one.
func (a *requests) cancel(id json.RawMessage) (any, error) {
	if len(id) == 0 || string(id) == "null" {
		return nil, errors.New(errors.InvalidRequest, "request_id is empty")
	}
	a.mutex.Lock()
	defer a.mutex.Unlock()
	found := false
	for r, cancel := range a.cancels {
		if bytes.Equal(r.ID, id) {
			cancel(errors.New(errors.Canceled, "operation canceled"))
			found = true
		}
	}
	return map[string]bool{"canceled": found}, nil
}

// serve answers requests until the input ends or a stop signal arrives, and prepares the sessions in the background.
// After the first signal running requests have the shutdown time to finish. A second signal cancels them.
func serve(e *engine.Engine, c *config.Config, input io.Reader, output io.Writer) bool {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.Prepare(ctx)
	return loop(e, c.ShutdownTimeout, signals, input, output)
}

// loop is serve with an explicit signal source.
func loop(e *engine.Engine, shutdown time.Duration, signals <-chan os.Signal, input io.Reader, output io.Writer) bool {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	stop := func() { cancel(errors.New(errors.ShuttingDown, "worker is stopping")) }
	var mutex sync.Mutex
	var failed atomic.Bool
	stopping := false
	send := func(line any) {
		mutex.Lock()
		defer mutex.Unlock()
		if write(output, line, false) != nil {
			failed.Store(true)
		}
	}
	reply := func(id json.RawMessage, result response) {
		result.ID = id
		send(result)
	}
	lines, ended := make(chan []byte), make(chan error, 1)
	go func() {
		reader := bufio.NewReaderSize(input, 64<<10)
		for {
			line, err := readLine(reader)
			if line != nil {
				select {
				case lines <- line:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				ended <- err
				return
			}
		}
	}()
	var group sync.WaitGroup
	var active requests
	queries := make(chan struct{}, maxQueries)
	for running := true; running; {
		select {
		case line := <-lines:
			r, err := readRequest(line)
			switch {
			case len(line) > maxLine:
				reply(nil, answer(nil, errors.New(errors.InvalidRequest, "request is larger than %d bytes", maxLine)))
				continue
			case err != nil:
				reply(r.ID, answer(nil, err))
				continue
			}
			if r.Op == "cancel" {
				reply(r.ID, answer(active.cancel(r.RequestID)))
				continue
			}
			if r.Progress {
				r.report = func(videoID string, progress engine.Progress) { send(event{r.ID, "progress", videoID, progress}) }
			}
			ctx, finish := active.start(ctx, &r)
			group.Go(func() {
				if r.Op != "download" {
					select {
					case queries <- struct{}{}:
						defer func() { <-queries }()
					case <-ctx.Done():
					}
				}
				data, err := handle(ctx, e, r)
				if err != nil && ctx.Err() != nil {
					err = context.Cause(ctx)
				}
				// The request ends before its answer, so a later cancellation does not find it.
				finish()
				reply(r.ID, answer(data, err))
			})
		case err := <-ended:
			if err != io.EOF {
				reply(nil, answer(nil, errors.New(errors.FileIO, "standard input: %v", err)))
				failed.Store(true)
			}
			running = false
		case <-signals:
			stopping = true
			running = false
		}
	}
	done := make(chan struct{})
	go func() {
		group.Wait()
		close(done)
	}()
	var limit <-chan time.Time
	if stopping {
		limit = time.After(shutdown)
	}
	for {
		select {
		case <-done:
			return !failed.Load()
		case <-limit:
			stop()
		case <-signals:
			stop()
		}
	}
}

// readLine returns the next line that is not empty. A line over the limit is read to its end and returned with one byte more than the limit.
func readLine(reader *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(line) <= maxLine {
			line = append(line, part[:min(len(part), maxLine+1-len(line))]...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if line = bytes.TrimSpace(line); len(line) > 0 || err != nil {
			if len(line) == 0 {
				return nil, err
			}
			return line, err
		}
	}
}
