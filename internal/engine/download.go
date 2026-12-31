package engine

import (
	"context"
	stderrors "errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"

	"ytsabr/internal/errors"
	"ytsabr/internal/media"
	"ytsabr/internal/sabr"
	"ytsabr/internal/youtube"
)

// DownloadOptions describes the files of one download.
type DownloadOptions struct {
	media.Preferences
	Subtitles SubtitleOptions
	Embed     bool
	Directory string
	Name      string
	Overwrite bool
	// MaxDuration is the greatest accepted duration in seconds, or zero for none.
	MaxDuration int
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
	return media.ValidateName(o.Name)
}

// checkDuration reports an error when a video is longer than the limit.
func (o DownloadOptions) checkDuration(video youtube.Video) error {
	if o.MaxDuration > 0 && video.DurationSeconds > o.MaxDuration {
		return errors.New(errors.DurationLimit, "video has %d seconds, above the limit of %d", video.DurationSeconds, o.MaxDuration)
	}
	return nil
}

// File is one written file.
type File struct {
	Type      string `json:"type"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	Language  string `json:"language,omitempty"`
}

// Download is the result of a download.
type Download struct {
	Video       youtube.Video `json:"video"`
	Files       []File        `json:"files"`
	Formats     []FormatInfo  `json:"formats"`
	UsedAccount bool          `json:"used_account"`
}

// Download writes the selected tracks of a video. Files appear in the directory only when they are complete.
// After a failure the received tracks stay in a hidden directory, and the next download with the same preferences continues them.
// A context canceled with the code Canceled as its cause removes them.
func (e *Engine) Download(ctx context.Context, videoID string, options DownloadOptions) (*Download, error) {
	if err := options.Validate(); err != nil {
		return nil, err
	}
	if _, err := exec.LookPath(e.config.FFmpeg); err != nil {
		return nil, errors.New(errors.DependencyMissing, "ffmpeg: %v", err)
	}
	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if e.config.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.config.Timeout)
		defer cancel()
	}
	if err := os.MkdirAll(options.Directory, 0o755); err != nil {
		return nil, errors.New(errors.FileIO, "%v", err)
	}
	work, err := os.MkdirTemp(options.Directory, workPrefix+"*")
	if err != nil {
		return nil, errors.New(errors.FileIO, "%v", err)
	}
	defer os.RemoveAll(work)
	removeAbandoned(options.Directory)
	tracks, err := openPartial(options.Directory, filepath.Join(work, "tracks"), videoID, options.Preferences)
	if err != nil {
		return nil, err
	}
	var result *Download
	err = e.withAccess(ctx, func(access youtube.Access) error {
		var err error
		result, err = e.download(ctx, access, videoID, options, work, tracks)
		return err
	})
	if err != nil {
		if !errors.Is(context.Cause(ctx), errors.Canceled) {
			tracks.keep()
		}
		return nil, err
	}
	return result, nil
}

// SubtitleFiles writes only the subtitles of a video.
func (e *Engine) SubtitleFiles(ctx context.Context, videoID string, options DownloadOptions) (*Download, error) {
	if err := options.Subtitles.Validate(); err != nil {
		return nil, err
	}
	if err := media.ValidateName(options.Name); err != nil {
		return nil, err
	}
	if len(options.Subtitles.Languages) == 0 {
		return nil, errors.New(errors.InvalidRequest, "subtitle language is empty")
	}
	if err := os.MkdirAll(options.Directory, 0o755); err != nil {
		return nil, errors.New(errors.FileIO, "%v", err)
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
		paths := make([]string, len(tracks))
		for index, track := range tracks {
			paths[index] = base + "." + track.Language + "." + options.Subtitles.Format
		}
		if err := options.available(paths...); err != nil {
			return err
		}
		for index, track := range tracks {
			content, err := player.ReadSubtitle(ctx, track, options.Subtitles.Format)
			if err != nil {
				return err
			}
			if err := os.WriteFile(paths[index], content, 0o644); err != nil {
				return errors.New(errors.FileIO, "%v", err)
			}
			result.Files = append(result.Files, File{Type: "subtitle", Path: paths[index], SizeBytes: int64(len(content)), Language: track.Language})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// available reports an error when a file exists and must not be replaced.
func (o DownloadOptions) available(paths ...string) error {
	for _, path := range paths {
		if _, err := os.Lstat(path); err == nil && !o.Overwrite {
			return errors.New(errors.OutputExists, "%s exists", path)
		} else if err != nil && !stderrors.Is(err, fs.ErrNotExist) {
			return errors.New(errors.FileIO, "%v", err)
		}
	}
	return nil
}

// output is a finished file in the work directory and its final path.
type output struct {
	File
	work string
}

// download runs one attempt: every input is written to the work directory and then moved. The tracks continue the earlier attempts.
func (e *Engine) download(ctx context.Context, access youtube.Access, videoID string, options DownloadOptions, work string, tracks *partial) (*Download, error) {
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
	main := output{File{Type: kind, Path: base + "." + selection.Extension, Language: language}, filepath.Join(work, "main")}
	outputs := []output{main}
	var embedded []media.Input
	format := options.Subtitles.Format
	if options.Embed {
		format = "vtt"
	}
	for _, track := range subtitles {
		file := output{File{Type: "subtitle", Path: base + "." + track.Language + "." + format, Language: track.Language}, filepath.Join(work, track.Language+"."+format)}
		if !options.Embed {
			outputs = append(outputs, file)
		} else {
			embedded = append(embedded, media.Input{Path: file.work, Language: track.Language})
		}
	}
	for _, file := range outputs {
		if err := options.available(file.Path); err != nil {
			return nil, err
		}
	}
	for _, track := range subtitles {
		content, err := player.ReadSubtitle(ctx, track, format)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(work, track.Language+"."+format), content, 0o644); err != nil {
			return nil, errors.New(errors.FileIO, "%v", err)
		}
	}
	sizes := []int64{selection.Audio.ContentLength}
	if selection.Video != nil {
		sizes = append(sizes, selection.Video.ContentLength)
	}
	progress := newMeter(options.Progress, sizes...)
	if err := e.stream(ctx, player, selection, tracks, progress); err != nil {
		return nil, err
	}
	var video *media.Input
	if selection.Video != nil {
		video = &media.Input{Path: tracks.path("video")}
	}
	progress.join()
	if err := media.Mux(ctx, e.config.FFmpeg, main.work, selection.Extension, video, media.Input{Path: tracks.path("audio"), Language: language}, embedded); err != nil {
		if errors.Is(err, errors.FFmpegFailed) {
			tracks.discard()
		}
		return nil, err
	}
	result := &Download{Video: player.Video, UsedAccount: access.Account}
	if selection.Video != nil {
		result.Formats = append(result.Formats, describe(*selection.Video))
	}
	result.Formats = append(result.Formats, describe(selection.Audio))
	for _, file := range outputs {
		info, err := os.Stat(file.work)
		if err == nil {
			file.SizeBytes = info.Size()
			err = os.Rename(file.work, file.Path)
		}
		if err != nil {
			return nil, errors.New(errors.FileIO, "%v", err)
		}
		result.Files = append(result.Files, file.File)
	}
	return result, nil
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
