// Command ytsabr searches and downloads YouTube videos. Every command prints JSON, and `ytsabr worker` keeps a process open.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"ytsabr/internal/config"
	"ytsabr/internal/engine"
	"ytsabr/internal/errors"
	"ytsabr/internal/youtube"
)

// version is set by the build.
var version = "dev"

const usage = `ytsabr searches and downloads YouTube videos.

USAGE:
    ytsabr <command> [flags] [arguments]

COMMANDS:
    info      <video>              Describe a video, its formats, audio languages and subtitles
    download  <video|playlist>...  Download videos or audio
    subtitles <video>...           Download only the subtitles
    search    <text>               Search videos, or playlists with --playlists
    playlist  <playlist>           List the videos of a playlist
    worker                         Read JSON requests from the standard input
    doctor                         Check ffmpeg, the cache directory and the cookies
    version                        Print the version

Run ytsabr <command> -h for the flags of a command.
`

// maxWidth is the greatest line length of a joined object in the pretty output.
const maxWidth = 180

// response is the output of a command and of a worker request.
type response struct {
	ID     json.RawMessage `json:"id,omitempty"`
	OK     bool            `json:"ok"`
	Target string          `json:"target,omitempty"`
	Data   any             `json:"data,omitempty"`
	Error  *errors.Error   `json:"error,omitempty"`
}

// answer builds a response from the result of an operation.
func answer(data any, err error) response {
	if err != nil {
		return response{Error: errors.From(err)}
	}
	return response{OK: true, Data: data}
}

// write encodes a value as one JSON document, in one line unless pretty is set.
func write(w io.Writer, value any, pretty bool) error {
	var document bytes.Buffer
	destination := w
	if pretty {
		destination = &document
	}
	encoder := json.NewEncoder(destination)
	encoder.SetEscapeHTML(false)
	if pretty {
		encoder.SetIndent("", "  ")
	}
	if err := encoder.Encode(value); err != nil || !pretty {
		return err
	}
	_, err := io.WriteString(w, compact(document.String()))
	return err
}

// compact joins the lines of every innermost object and list of an indented document when they fit in maxWidth.
func compact(document string) string {
	var lines []string
	open := -1
	for line := range strings.SplitSeq(document, "\n") {
		lines = append(lines, line)
		content := strings.TrimLeft(line, " ")
		switch {
		case strings.HasSuffix(line, "{") || strings.HasSuffix(line, "["):
			open = len(lines) - 1
		case strings.HasPrefix(content, "}") || strings.HasPrefix(content, "]"):
			if open >= 0 {
				joined := lines[open]
				for index, inner := range lines[open+1 : len(lines)-1] {
					if index > 0 {
						joined += " "
					}
					joined += strings.TrimLeft(inner, " ")
				}
				if joined += content; len(joined) <= maxWidth {
					lines = append(lines[:open], joined)
				}
			}
			open = -1
		}
	}
	return strings.Join(lines, "\n")
}

// main runs the command and exits with status 1 after a failure.
func main() {
	if len(os.Args) < 2 || os.Args[1] == "help" || os.Args[1] == "-h" || os.Args[1] == "--help" {
		fmt.Print(usage)
		return
	}
	if !run(os.Args[1], os.Args[2:], os.Stdin, os.Stdout, os.Stderr) {
		os.Exit(1)
	}
}

// run parses the flags of a command, runs it and prints the result. It reports success.
func run(command string, arguments []string, input io.Reader, output, messages io.Writer) bool {
	flags := flag.NewFlagSet("ytsabr "+command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	common, err := config.Bind(flags)
	options := defaults()
	playlists, limit, query := false, 1, ""
	switch command {
	case "download", "subtitles":
		if command == "download" {
			bindDownload(flags, &options)
		} else {
			bindSubtitles(flags, &options)
		}
		flags.IntVar(&limit, "limit", 100, "videos read from each playlist, or found by --search (default 1)")
		flags.StringVar(&query, "search", "", "also use the first videos found by this text")
		flags.IntVar(&options.MaxDuration, "max-duration-seconds", 0, "greatest video duration, 0 for none")
	case "search":
		flags.BoolVar(&playlists, "playlists", false, "search playlists instead of videos")
		flags.IntVar(&limit, "limit", 10, "number of results")
		flags.IntVar(&options.MaxDuration, "max-duration-seconds", 0, "greatest video duration, 0 for none")
	case "playlist":
		flags.IntVar(&limit, "limit", 100, "number of videos")
	case "info", "worker", "doctor", "version":
	default:
		err = errors.New(errors.InvalidRequest, "command %q is unknown", command)
	}
	var targets []string
	if err == nil {
		if targets, err = parse(flags, arguments); stderrors.Is(err, flag.ErrHelp) {
			flags.SetOutput(messages)
			flags.Usage()
			return true
		} else if err != nil {
			err = errors.New(errors.InvalidRequest, "%v", err)
		}
	}
	content := output
	if options.InMemory {
		output = messages
	}
	finish := func(data any, err error) bool {
		result := answer(data, err)
		return write(output, result, common != nil && common.Pretty) == nil && result.OK
	}
	switch {
	case err != nil:
		return finish(nil, err)
	case len(targets) > 0 && (command == "worker" || command == "doctor" || command == "version"):
		return finish(nil, errors.New(errors.InvalidRequest, "%s accepts no argument", command))
	case command == "version":
		return finish(map[string]string{"version": version, "platform": runtime.GOOS + "/" + runtime.GOARCH, "go": runtime.Version()}, nil)
	case limit < 1:
		return finish(nil, errors.New(errors.InvalidRequest, "limit is not positive"))
	case options.MaxDuration < 0:
		return finish(nil, errors.New(errors.InvalidRequest, "max duration is negative"))
	}
	e, err := engine.New(common)
	if err != nil {
		return finish(nil, err)
	}
	if command == "worker" {
		return serve(e, common, input, output)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch command {
	case "doctor":
		return finish(doctor(ctx, e, common))
	case "search":
		return finish(search(ctx, e, strings.Join(targets, " "), playlists, limit, options.MaxDuration))
	case "download", "subtitles":
		if query != "" {
			count := 1
			flags.Visit(func(set *flag.Flag) {
				if set.Name == "limit" {
					count = limit
				}
			})
			started := time.Now()
			found, err := firstVideos(ctx, e, query, count, options.MaxDuration)
			options.SearchTime = time.Since(started)
			if err != nil {
				return finish(nil, err)
			}
			targets = append(targets, found...)
		}
		if options.InMemory {
			return finish(stream(ctx, e, targets, options, content))
		}
		return batch(ctx, e, command, targets, options, limit, common.Concurrency, output, common.Pretty)
	}
	if len(targets) != 1 {
		return finish(nil, errors.New(errors.InvalidRequest, "%s needs one target", command))
	}
	if command == "info" {
		return finish(info(ctx, e, targets[0]))
	}
	return finish(playlist(ctx, e, targets[0], limit))
}

// parse reads flags before, between and after the arguments, and returns the arguments. Every value after -- is an argument.
// A video identifier can start with a hyphen, so an unknown flag in that form is an argument too.
func parse(flags *flag.FlagSet, arguments []string) ([]string, error) {
	var values []string
	for len(arguments) > 0 {
		err := flags.Parse(arguments)
		rest := flags.Args()
		last := arguments[max(len(arguments)-len(rest)-1, 0)]
		if err != nil {
			videoID, _, _ := youtube.ParseTarget(last)
			if !strings.HasPrefix(err.Error(), "flag provided but not defined") || videoID == "" || strings.HasPrefix(last, "--") {
				return nil, err
			}
			values, arguments = append(values, last), rest
			continue
		}
		if len(rest) == 0 || len(rest) < len(arguments) && last == "--" {
			return append(values, rest...), nil
		}
		values, arguments = append(values, rest[0]), rest[1:]
	}
	return values, nil
}

// defaults returns the options of a download without flags.
func defaults() engine.DownloadOptions {
	options := engine.DownloadOptions{Directory: ".", Name: "{title} [{id}]"}
	options.MaxHeight, options.Container = 1080, "auto"
	options.VideoCodecs, options.AudioCodecs = []string{"h264", "vp9", "av1"}, []string{"aac", "opus"}
	options.Subtitles.Format = "srt"
	return options
}

// bindSubtitles registers the flags of subtitles and files.
func bindSubtitles(flags *flag.FlagSet, o *engine.DownloadOptions) {
	list(flags, "subtitles", "subtitle languages separated by commas, or all", &o.Subtitles.Languages)
	flags.BoolVar(&o.Subtitles.Automatic, "auto-subtitles", false, "accept automatic subtitles when there is no uploaded one")
	flags.StringVar(&o.Subtitles.Format, "subtitle-format", o.Subtitles.Format, "subtitle format: srt or vtt")
	flags.StringVar(&o.Directory, "output-dir", o.Directory, "directory of the files")
	flags.StringVar(&o.Name, "name", o.Name, "file name with {title}, {id}, {author}, {language} and {height}")
	flags.BoolVar(&o.Overwrite, "overwrite", false, "replace existing files")
	flags.BoolVar(&o.Reuse, "reuse", false, "return existing files instead of an error, without checking their content")
}

// bindDownload registers the flags of a download.
func bindDownload(flags *flag.FlagSet, o *engine.DownloadOptions) {
	bindSubtitles(flags, o)
	flags.BoolVar(&o.InMemory, "stdout", false, "write the file of one video to the standard output, and the JSON to the standard error")
	flags.BoolVar(&o.Embed, "embed-subtitles", false, "store the subtitles inside the video")
	flags.BoolVar(&o.AudioOnly, "audio-only", false, "download only the audio")
	flags.IntVar(&o.MaxHeight, "max-height", o.MaxHeight, "greatest video height")
	list(flags, "video-codec", "accepted video codecs in order of preference: h264, vp9, av1", &o.VideoCodecs)
	list(flags, "audio-codec", "accepted audio codecs in order of preference: aac, opus", &o.AudioCodecs)
	flags.IntVar(&o.VideoItag, "video-itag", 0, "exact video format, see info")
	flags.IntVar(&o.AudioItag, "audio-itag", 0, "exact audio format, see info")
	flags.StringVar(&o.Preferences.Language, "audio-language", "", "audio language code; the original audio when empty")
	flags.StringVar(&o.Container, "container", o.Container, "video container: auto, mp4, mkv or webm")
}

// list registers a flag with values separated by commas.
func list(flags *flag.FlagSet, name, usage string, target *[]string) {
	if len(*target) > 0 {
		usage += " (default " + strings.Join(*target, ",") + ")"
	}
	flags.Func(name, usage, func(raw string) error {
		*target = nil
		for value := range strings.SplitSeq(raw, ",") {
			if value = strings.TrimSpace(value); value != "" {
				*target = append(*target, value)
			}
		}
		return nil
	})
}

// info describes one video.
func info(ctx context.Context, e *engine.Engine, target string) (any, error) {
	videoID, err := videoTarget(target)
	if err != nil {
		return nil, err
	}
	return e.Info(ctx, videoID)
}

// videoTarget returns the video of a target.
func videoTarget(target string) (string, error) {
	videoID, _, err := youtube.ParseTarget(target)
	if err == nil && videoID == "" {
		err = errors.New(errors.InvalidRequest, "target is not a video")
	}
	return videoID, err
}

// playlist lists the videos of a playlist.
func playlist(ctx context.Context, e *engine.Engine, target string, limit int) (any, error) {
	_, playlistID, err := youtube.ParseTarget(target)
	if err == nil && playlistID == "" {
		err = errors.New(errors.InvalidRequest, "target is not a playlist")
	}
	if err != nil {
		return nil, err
	}
	return e.API().ReadPlaylist(ctx, playlistID, limit)
}

// search finds videos or playlists. A duration limit in seconds excludes longer videos and live streams.
func search(ctx context.Context, e *engine.Engine, query string, playlists bool, limit, maxDuration int) (any, error) {
	switch {
	case strings.TrimSpace(query) == "":
		return nil, errors.New(errors.InvalidRequest, "search text is empty")
	case playlists && maxDuration > 0:
		return nil, errors.New(errors.InvalidRequest, "max duration is only for videos")
	case playlists:
		return e.API().SearchPlaylists(ctx, query, limit)
	}
	return e.API().SearchVideos(ctx, query, limit, func(video youtube.Video) bool { return withinDuration(video, maxDuration) })
}

// withinDuration reports whether a video respects a duration limit in seconds. Zero is no limit.
func withinDuration(video youtube.Video, limit int) bool {
	return limit == 0 || video.DurationSeconds > 0 && video.DurationSeconds <= limit
}

// firstVideos returns up to count videos of a search, without live streams and videos over the duration limit.
func firstVideos(ctx context.Context, e *engine.Engine, query string, count, maxDuration int) ([]string, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New(errors.InvalidRequest, "search text is empty")
	}
	videos, err := e.API().SearchVideos(ctx, query, count, func(video youtube.Video) bool {
		// A video without a duration did not start yet.
		return !video.IsLive && video.DurationSeconds > 0 && withinDuration(video, maxDuration)
	})
	if err != nil {
		return nil, err
	}
	if len(videos) == 0 {
		return nil, errors.New(errors.NoResults, "search found no matching video")
	}
	var found []string
	for _, video := range videos {
		found = append(found, video.ID)
	}
	return found, nil
}

// stream writes the file of one video to an output and returns its description.
func stream(ctx context.Context, e *engine.Engine, targets []string, options engine.DownloadOptions, output io.Writer) (any, error) {
	if len(targets) != 1 {
		return nil, errors.New(errors.InvalidRequest, "stdout needs one video")
	}
	if len(options.Subtitles.Languages) > 0 && !options.Embed {
		return nil, errors.New(errors.InvalidRequest, "stdout accepts only embedded subtitles")
	}
	videoID, err := videoTarget(targets[0])
	if err != nil {
		return nil, err
	}
	result, err := e.Download(ctx, videoID, options)
	if err != nil {
		return nil, err
	}
	if _, err := output.Write(result.Files[0].Content); err != nil {
		return nil, errors.New(errors.FileIO, "standard output: %v", err)
	}
	result.Files[0].Content = nil
	return result, nil
}

// fetch downloads the files of one video.
func fetch(ctx context.Context, e *engine.Engine, command, videoID string, options engine.DownloadOptions) (any, error) {
	if command == "subtitles" {
		return e.SubtitleFiles(ctx, videoID, options)
	}
	return e.Download(ctx, videoID, options)
}

// batch downloads every target. One video prints one document; more videos print one line each, in completion order.
func batch(ctx context.Context, e *engine.Engine, command string, targets []string, options engine.DownloadOptions, limit, concurrency int, output io.Writer, pretty bool) bool {
	var videos []string
	many, success := len(targets) > 1, true
	for _, target := range targets {
		videoID, playlistID, err := youtube.ParseTarget(target)
		var list *youtube.Playlist
		if err == nil && playlistID != "" {
			many = true
			list, err = e.API().ReadPlaylist(ctx, playlistID, limit)
		}
		switch {
		case err != nil:
			success = false
			result := answer(nil, err)
			result.Target = target
			write(output, result, pretty && !many)
		case list != nil:
			if len(list.Videos) == 0 {
				success = false
				result := answer(nil, errors.New(errors.PlaylistUnavailable, "playlist has no videos"))
				result.Target = target
				write(output, result, false)
			}
			for _, video := range list.Videos {
				videos = append(videos, video.ID)
			}
		default:
			videos = append(videos, videoID)
		}
	}
	if len(targets) == 0 {
		write(output, answer(nil, errors.New(errors.InvalidRequest, "%s needs a target", command)), pretty)
		return false
	}
	var group sync.WaitGroup
	var mutex sync.Mutex
	limiter := make(chan struct{}, concurrency)
	for _, videoID := range videos {
		limiter <- struct{}{}
		group.Go(func() {
			defer func() { <-limiter }()
			result := answer(fetch(ctx, e, command, videoID, options))
			if many {
				result.Target = videoID
			}
			mutex.Lock()
			defer mutex.Unlock()
			if write(output, result, pretty && !many) != nil || !result.OK {
				success = false
			}
		})
	}
	group.Wait()
	return success
}

// doctor checks the local requirements. It sends no request.
func doctor(ctx context.Context, e *engine.Engine, c *config.Config) (any, error) {
	text, err := exec.CommandContext(ctx, c.FFmpeg, "-hide_banner", "-version").Output()
	if err != nil {
		return nil, errors.New(errors.DependencyMissing, "ffmpeg: %v", err)
	}
	ffmpeg, _, _ := strings.Cut(string(text), "\n")
	probe, err := os.CreateTemp(c.CacheDir, "probe-*")
	if err != nil {
		return nil, errors.New(errors.FileIO, "%v", err)
	}
	probe.Close()
	os.Remove(probe.Name())
	return map[string]any{"ffmpeg": strings.TrimSpace(ffmpeg), "cache_dir": c.CacheDir, "cookies": c.Cookies != "" && c.Account != config.AccountNever, "account": c.Account, "clients": e.API().Clients()}, nil
}
