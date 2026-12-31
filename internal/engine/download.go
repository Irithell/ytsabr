package engine

import (
	"context"
	stderrors "errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/media"
	"github.com/Irithell/ytsabr/internal/sabr"
	"github.com/Irithell/ytsabr/internal/youtube"
)

// DownloadOptions describes the files of one download.
type DownloadOptions struct {
	media.Preferences
	Subtitles SubtitleOptions
	Embed     bool
	Directory string
	Name      string
	Overwrite bool
	// Reuse returns files that already exist instead of an error. Their content is not checked.
	Reuse bool
	// InMemory returns the content of the files and writes nothing to the directory.
	InMemory bool
	// MaxDuration is the greatest accepted duration in seconds, or zero for none.
	MaxDuration int
	// SearchTime is the time that finding the video took. It is part of the timing of the result.
	SearchTime time.Duration
	// Progress receives the state of the download, in order and before the result. It is optional.
	Progress func(Progress)
}

// Validate checks values that do not depend on a video.
func (o DownloadOptions) Validate() error {
	if err := o.Preferences.Validate(); err != nil {
		return err
	}
	if err := o.Subtitles.Validate(); err != nil {
		return err
	}
	if o.Embed && (o.AudioOnly || len(o.Subtitles.Languages) == 0) {
		return errors.New(errors.InvalidRequest, "embedded subtitles need a video and a subtitle language")
	}
	return o.validateOutput()
}

// validateOutput checks the name and the options of the files.
func (o DownloadOptions) validateOutput() error {
	switch {
	case o.Overwrite && o.Reuse:
		return errors.New(errors.InvalidRequest, "overwrite and reuse are exclusive")
	case o.InMemory && (o.Overwrite || o.Reuse):
		return errors.New(errors.InvalidRequest, "overwrite and reuse are only for files on disk")
	}
	return media.ValidateName(o.Name)
}

// checkDuration reports an error when a video is longer than the limit.
func (o DownloadOptions) checkDuration(video youtube.Video) error {
	if o.MaxDuration > 0 && video.DurationSeconds > o.MaxDuration {
		return errors.New(errors.DurationLimit, "video has %d seconds, above the limit of %d", video.DurationSeconds, o.MaxDuration)
	}
	return nil
}

// File is one finished file. A file on disk has a path, and a file in memory has a name and its content, which is Base64 in JSON.
type File struct {
	Type      string `json:"type"`
	Path      string `json:"path,omitempty"`
	Name      string `json:"name,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
	Language  string `json:"language,omitempty"`
	Reused    bool   `json:"reused,omitempty"`
	Content   []byte `json:"content,omitempty"`
}

// Download is the result of a download.
type Download struct {
	Video       youtube.Video `json:"video"`
	Files       []File        `json:"files"`
	Formats     []FormatInfo  `json:"formats"`
	UsedAccount bool          `json:"used_account"`
	// Timing is absent for subtitles without a download.
	Timing *Timing `json:"timing,omitempty"`
}

// Download writes the selected tracks of a video. Files appear in the directory only when they are complete.
// After a failure the received tracks stay in a hidden directory, and the next download with the same preferences continues them.
// A context canceled with the code Canceled as its cause removes them.
func (e *Engine) Download(ctx context.Context, videoID string, options DownloadOptions) (*Download, error) {
	if err := options.Validate(); err != nil {
		return nil, err
	}
	if err := media.FindFFmpeg(e.config.FFmpeg); err != nil {
		return nil, err
	}
	started, timing := time.Now(), &Timing{Search: options.SearchTime.Milliseconds()}
	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	timing.Waiting = time.Since(started).Milliseconds()
	if e.config.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.config.Timeout)
		defer cancel()
	}
	files := &workspace{inMemory: options.InMemory}
	defer files.close()
	tracks := &partial{workspace: files, tracks: map[string]*savedTrack{}}
	if !options.InMemory {
		if err := os.MkdirAll(options.Directory, 0o755); err != nil {
			return nil, errors.New(errors.FileIO, "%v", err)
		}
		work, err := os.MkdirTemp(options.Directory, workPrefix+"*")
		if err != nil {
			return nil, errors.New(errors.FileIO, "%v", err)
		}
		defer os.RemoveAll(work)
		files.directory = work
		removeAbandoned(options.Directory)
		if tracks, err = openPartial(options.Directory, filepath.Join(work, "tracks"), videoID, options.Preferences); err != nil {
			return nil, err
		}
	}
	var result *Download
	err := e.withAccess(ctx, func(access youtube.Access) error {
		var err error
		result, err = e.download(ctx, access, videoID, options, files, tracks, timing)
		return err
	})
	if err != nil {
		if !errors.Is(context.Cause(ctx), errors.Canceled) {
			tracks.keep()
		}
		return nil, err
	}
	timing.finish(time.Since(started))
	result.Timing = timing
	return result, nil
}

// SubtitleFiles writes only the subtitles of a video.
func (e *Engine) SubtitleFiles(ctx context.Context, videoID string, options DownloadOptions) (*Download, error) {
	if err := options.Subtitles.Validate(); err != nil {
		return nil, err
	}
	if err := options.validateOutput(); err != nil {
		return nil, err
	}
	if len(options.Subtitles.Languages) == 0 {
		return nil, errors.New(errors.InvalidRequest, "subtitle language is empty")
	}
	if !options.InMemory {
		if err := os.MkdirAll(options.Directory, 0o755); err != nil {
			return nil, errors.New(errors.FileIO, "%v", err)
		}
	}
	var result *Download
	err := e.withAccess(ctx, func(access youtube.Access) error {
		player, err := e.api.Player(ctx, access, videoID)
		if err != nil {
			return err
		}
		if err := options.checkDuration(player.Video); err != nil {
			return err
		}
		tracks, err := options.Subtitles.choose(player.Subtitles)
		if err != nil {
			return err
		}
		base := filepath.Join(options.Directory, media.FileName(options.Name, player.Video, nil))
		result = &Download{Video: player.Video, Files: []File{}, Formats: []FormatInfo{}, UsedAccount: access.Account}
		files := make([]File, len(tracks))
		for index, track := range tracks {
			files[index] = File{Type: "subtitle", Path: base + "." + track.Language + "." + options.Subtitles.Format, Language: track.Language}
			if err := options.available(files[index].Path); err != nil {
				return err
			}
		}
		for index, file := range files {
			if options.reuses(file.Path) {
				if err := file.reuse(); err != nil {
					return err
				}
				result.Files = append(result.Files, file)
				continue
			}
			content, err := player.ReadSubtitle(ctx, tracks[index], options.Subtitles.Format)
			if err != nil {
				return err
			}
			file.SizeBytes = int64(len(content))
			if options.InMemory {
				file.Name, file.Path, file.Content = filepath.Base(file.Path), "", content
			} else if err := os.WriteFile(file.Path, content, 0o644); err != nil {
				return errors.New(errors.FileIO, "%v", err)
			}
			result.Files = append(result.Files, file)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// available reports an error when a file exists and must not be replaced.
func (o DownloadOptions) available(path string) error {
	if o.InMemory || o.reuses(path) {
		return nil
	}
	if _, err := os.Lstat(path); err == nil && !o.Overwrite {
		return errors.New(errors.OutputExists, "%s exists", path)
	} else if err != nil && !stderrors.Is(err, fs.ErrNotExist) {
		return errors.New(errors.FileIO, "%v", err)
	}
	return nil
}

// reuses reports whether a file that exists is part of the result.
func (o DownloadOptions) reuses(path string) bool { return o.Reuse && existing(path) }

// reuse describes a file that exists.
func (f *File) reuse() error {
	info, err := os.Stat(f.Path)
	if err != nil {
		return errors.New(errors.FileIO, "%v", err)
	}
	f.SizeBytes, f.Reused = info.Size(), true
	return nil
}

// output is a file of the result and the name of its working file.
type output struct {
	File
	work string
}

// finish moves a working file to its path, or reads it when the result is in memory.
func (o *output) finish(options DownloadOptions, files *workspace) error {
	if options.reuses(o.Path) {
		return o.reuse()
	}
	path, err := files.path(o.work)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return errors.New(errors.FileIO, "%v", err)
	}
	o.SizeBytes = info.Size()
	if options.InMemory {
		o.Name, o.Path = filepath.Base(o.Path), ""
		o.Content, err = os.ReadFile(path)
		files.remove(o.work)
	} else {
		err = os.Rename(path, o.Path)
	}
	if err != nil {
		return errors.New(errors.FileIO, "%v", err)
	}
	return nil
}

// download runs one attempt: every input is a working file until the result is complete. The tracks continue the earlier attempts.
func (e *Engine) download(ctx context.Context, access youtube.Access, videoID string, options DownloadOptions, files *workspace, tracks *partial, timing *Timing) (*Download, error) {
	player, err := e.api.Player(ctx, access, videoID)
	if err != nil {
		return nil, err
	}
	if player.Video.IsLive {
		return nil, errors.New(errors.LiveNotSupported, "video is a live stream")
	}
	if err := options.checkDuration(player.Video); err != nil {
		return nil, err
	}
	selection, err := media.Choose(player.Formats, options.Preferences)
	if err != nil {
		return nil, err
	}
	subtitles, err := options.Subtitles.choose(player.Subtitles)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(options.Directory, media.FileName(options.Name, player.Video, selection))
	language, _ := selection.Audio.Language()
	kind := "video"
	if selection.Video == nil {
		kind = "audio"
	}
	outputs := []output{{File{Type: kind, Path: base + "." + selection.Extension, Language: language}, "main"}}
	var embedded []media.Input
	format := options.Subtitles.Format
	if options.Embed {
		format = "vtt"
	}
	for _, track := range subtitles {
		if !options.Embed {
			outputs = append(outputs, output{File{Type: "subtitle", Path: base + "." + track.Language + "." + format, Language: track.Language}, track.Language + "." + format})
		}
	}
	for _, file := range outputs {
		if err := options.available(file.Path); err != nil {
			return nil, err
		}
	}
	reused := options.reuses(outputs[0].Path)
	for index, track := range subtitles {
		if options.Embed && reused || !options.Embed && options.reuses(outputs[index+1].Path) {
			continue
		}
		path, err := files.path(track.Language + "." + format)
		if err != nil {
			return nil, err
		}
		content, err := player.ReadSubtitle(ctx, track, format)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return nil, errors.New(errors.FileIO, "%v", err)
		}
		if options.Embed {
			embedded = append(embedded, media.Input{Path: path, Language: track.Language})
		}
	}
	result := &Download{Video: player.Video, Formats: []FormatInfo{}, UsedAccount: access.Account}
	joining := time.Now()
	if !reused {
		if joining, err = e.build(ctx, player, selection, options, files, tracks, embedded, timing); err != nil {
			return nil, err
		}
		if selection.Video != nil {
			result.Formats = append(result.Formats, describe(*selection.Video))
		}
		result.Formats = append(result.Formats, describe(selection.Audio))
	}
	for _, file := range outputs {
		if err := file.finish(options, files); err != nil {
			return nil, err
		}
		result.Files = append(result.Files, file.File)
	}
	timing.Joining = time.Since(joining).Milliseconds()
	return result, nil
}

// build downloads the tracks and joins them in the main working file. It returns the time at which the joining started.
func (e *Engine) build(ctx context.Context, player *youtube.Player, selection *media.Selection, options DownloadOptions, files *workspace, tracks *partial, subtitles []media.Input, timing *Timing) (time.Time, error) {
	names, sizes := []string{"audio"}, []int64{selection.Audio.ContentLength}
	if selection.Video != nil {
		names, sizes = append(names, "video"), append(sizes, selection.Video.ContentLength)
	}
	progress := newMeter(options.Progress, sizes...)
	if limit := int64(e.config.MaxMemory) << 20; options.InMemory && progress.TotalBytes > limit {
		return time.Time{}, errors.New(errors.SizeLimit, "download has %d bytes, above the memory limit of %d", progress.TotalBytes, limit)
	}
	streaming := time.Now()
	err := e.stream(ctx, player, selection, tracks, progress)
	timing.Download += time.Since(streaming).Milliseconds()
	if err != nil {
		return time.Time{}, err
	}
	joining := time.Now()
	inputs := make([]media.Input, len(names))
	for index, name := range names {
		if inputs[index].Path, err = tracks.path(name); err != nil {
			return time.Time{}, err
		}
	}
	inputs[0].Language, _ = selection.Audio.Language()
	var video *media.Input
	if selection.Video != nil {
		video = &inputs[1]
	}
	path, err := files.path("main")
	if err != nil {
		return time.Time{}, err
	}
	progress.join()
	if err := media.Mux(ctx, e.config.FFmpeg, path, selection.Extension, video, inputs[0], subtitles); err != nil {
		if errors.Is(err, errors.FFmpegFailed) {
			tracks.discard()
		}
		return time.Time{}, err
	}
	for _, name := range names {
		tracks.remove(name)
	}
	return joining, nil
}

// stream downloads the selected tracks from their last complete segments and checks their sizes.
func (e *Engine) stream(ctx context.Context, player *youtube.Player, selection *media.Selection, tracks *partial, progress *meter) error {
	source, err := player.Source(ctx)
	if err != nil {
		return err
	}
	options := sabr.Options{HTTP: http.DefaultClient, Client: player.Client, VideoID: player.Video.ID, Source: source, Reload: player.Reload}
	sizes := map[string]int64{}
	open := func(name string, format youtube.Format) (sabr.Track, func() error, error) {
		file, state, err := tracks.open(name, format.Stream())
		if err != nil {
			return sabr.Track{}, nil, err
		}
		sizes[name] = format.ContentLength
		return sabr.Track{Format: format.Stream(), Output: io.MultiWriter(file, progress), State: state}, file.Close, nil
	}
	if selection.Video != nil {
		track, closeFile, err := open("video", *selection.Video)
		if err != nil {
			return err
		}
		defer closeFile()
		options.Video = &track
	}
	track, closeFile, err := open("audio", selection.Audio)
	if err != nil {
		return err
	}
	defer closeFile()
	options.Audio = track
	written := tracks.bytes()
	progress.start(written)
	err = sabr.Download(ctx, options)
	invalid := errors.Is(err, errors.StreamFailed) && tracks.bytes() == written
	for name, size := range sizes {
		if got := tracks.tracks[name].State.Bytes; err == nil && size > 0 && got != size {
			err, invalid = errors.New(errors.StreamFailed, "track has %d of %d bytes", got, size), true
		}
	}
	if invalid {
		tracks.discard()
		if written > 0 {
			// Saved content can be the cause. The next call starts without it, so this happens once.
			return e.stream(ctx, player, selection, tracks, progress)
		}
	}
	return err
}
