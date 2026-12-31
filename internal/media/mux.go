package media

import (
	"context"
	stderrors "errors"
	"fmt"
	"io/fs"
	"os/exec"

	"golang.org/x/text/language"

	"github.com/Irithell/ytsabr/internal/errors"
)

// Input is one file to join. The language is optional.
type Input struct {
	Path     string
	Language string
}

// FindFFmpeg checks that the ffmpeg binary exists.
func FindFFmpeg(path string) error {
	_, err := exec.LookPath(path)
	var lookup *exec.Error
	if stderrors.As(err, &lookup) {
		err = lookup.Err
	}
	if err != nil {
		return errors.New(errors.DependencyMissing, "ffmpeg: %v", err)
	}
	return nil
}

// Mux joins tracks into one file without encoding them. The extension selects the container.
func Mux(ctx context.Context, ffmpeg, output, extension string, video *Input, audio Input, subtitles []Input) error {
	arguments := []string{"-v", "error", "-nostdin", "-y"}
	inputs := []Input{audio}
	if video != nil {
		inputs = []Input{*video, audio}
	}
	inputs = append(inputs, subtitles...)
	for _, input := range inputs {
		arguments = append(arguments, "-i", input.Path)
	}
	for index := range inputs {
		arguments = append(arguments, "-map", fmt.Sprint(index, ":0"))
	}
	arguments = append(arguments, "-c", "copy")
	if len(subtitles) > 0 {
		arguments = append(arguments, "-c:s", map[string]string{"mp4": "mov_text", "mkv": "srt", "webm": "webvtt"}[extension])
	}
	if code := iso(audio.Language); code != "" {
		arguments = append(arguments, "-metadata:s:a:0", "language="+code)
	}
	for index, subtitle := range subtitles {
		arguments = append(arguments, fmt.Sprint("-metadata:s:s:", index), "language="+iso(subtitle.Language))
	}
	if extension == "mp4" || extension == "m4a" {
		arguments = append(arguments, "-movflags", "+faststart")
	}
	muxer := map[string]string{"mp4": "mp4", "m4a": "ipod", "mkv": "matroska", "webm": "webm", "opus": "ogg"}[extension]
	command := exec.CommandContext(ctx, ffmpeg, append(arguments, "-f", muxer, output)...)
	text, err := command.CombinedOutput()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case stderrors.Is(err, exec.ErrNotFound) || stderrors.Is(err, fs.ErrNotExist):
		return errors.New(errors.DependencyMissing, "ffmpeg: %v", err)
	case err != nil:
		return errors.New(errors.FFmpegFailed, "%v: %.300s", err, text)
	}
	return nil
}

// iso converts a language code to the three-letter form used by media containers.
func iso(code string) string {
	tag, err := language.Parse(code)
	if code == "" || err != nil {
		return ""
	}
	base, _ := tag.Base()
	return base.ISO3()
}
