// Package media selects formats, names files and joins tracks.
package media

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/youtube"
)

// Preferences describes the wanted tracks. Codec lists go from the most to the least wanted.
type Preferences struct {
	AudioOnly   bool
	MaxHeight   int
	VideoCodecs []string
	AudioCodecs []string
	VideoItag   int
	AudioItag   int
	Language    string
	Container   string
}

// Selection is the chosen tracks and the extension of the file that holds them. Video is nil for audio.
type Selection struct {
	Video     *youtube.Format
	Audio     youtube.Format
	Extension string
}

// containers lists the codecs that each video container accepts.
var containers = map[string][]string{
	"mp4": {"h264", "vp9", "av1", "aac", "opus"}, "webm": {"vp9", "av1", "opus"}, "mkv": {"h264", "vp9", "av1", "aac", "opus"},
}

// Validate checks values that do not depend on a video.
func (p Preferences) Validate() error {
	for _, list := range []struct {
		name          string
		values, known []string
	}{{"video codec", p.VideoCodecs, []string{"h264", "vp9", "av1"}}, {"audio codec", p.AudioCodecs, []string{"aac", "opus"}}} {
		if len(list.values) == 0 {
			return errors.New(errors.InvalidRequest, "%s list is empty", list.name)
		}
		for _, value := range list.values {
			if !slices.Contains(list.known, value) {
				return errors.New(errors.InvalidRequest, "%s %q is unknown", list.name, value)
			}
		}
	}
	switch {
	case p.MaxHeight < 1:
		return errors.New(errors.InvalidRequest, "max height is not positive")
	case p.Container != "auto" && containers[p.Container] == nil:
		return errors.New(errors.InvalidRequest, "container %q is unknown", p.Container)
	case p.AudioOnly && p.Container != "auto":
		return errors.New(errors.InvalidRequest, "container is only for video")
	case p.AudioOnly && p.VideoItag != 0:
		return errors.New(errors.InvalidRequest, "video itag is only for video")
	}
	return nil
}

// Choose selects the tracks of a video. The shorter side of the video is its height.
func Choose(formats []youtube.Format, p Preferences) (*Selection, error) {
	audio, err := chooseAudio(formats, p)
	if err != nil {
		return nil, err
	}
	_, audioCodec := audio.Kind()
	if p.AudioOnly {
		return &Selection{Audio: audio, Extension: map[string]string{"aac": "m4a", "opus": "opus"}[audioCodec]}, nil
	}
	var videos []youtube.Format
	lowest := 0
	for _, format := range formats {
		kind, codec := format.Kind()
		if kind != "video" {
			continue
		}
		switch {
		case p.VideoItag != 0:
			if format.Itag == p.VideoItag {
				videos = append(videos, format)
			}
		case !slices.Contains(p.VideoCodecs, codec) || !accepts(p.Container, codec):
		case Height(format) > p.MaxHeight:
			lowest = min(cmp.Or(lowest, Height(format)), Height(format))
		default:
			videos = append(videos, format)
		}
	}
	switch {
	case len(videos) > 0:
	case p.VideoItag != 0:
		return nil, errors.New(errors.FormatNotFound, "video format %d is not available", p.VideoItag)
	case lowest > 0:
		return nil, errors.New(errors.FormatNotFound, "lowest video format has height %d, above the limit of %d", lowest, p.MaxHeight)
	default:
		return nil, errors.New(errors.FormatNotFound, "no video format has codec %s and container %s", strings.Join(p.VideoCodecs, " or "), p.Container)
	}
	video := slices.MaxFunc(videos, func(a, b youtube.Format) int {
		_, first := a.Kind()
		_, second := b.Kind()
		return cmp.Or(
			cmp.Compare(Height(a), Height(b)),
			compareBool(!a.IsHDR(), !b.IsHDR()),
			cmp.Compare(slices.Index(p.VideoCodecs, second), slices.Index(p.VideoCodecs, first)),
			cmp.Compare(a.FPS, b.FPS),
			cmp.Compare(a.Bitrate, b.Bitrate),
		)
	})
	_, videoCodec := video.Kind()
	extension := p.Container
	if extension == "auto" {
		switch {
		case videoCodec != "vp9" && audioCodec == "aac":
			extension = "mp4"
		case videoCodec != "h264" && audioCodec == "opus":
			extension = "webm"
		default:
			extension = "mkv"
		}
	}
	if !accepts(extension, videoCodec) || !accepts(extension, audioCodec) {
		return nil, errors.New(errors.FormatNotFound, "container %s does not accept %s and %s", extension, videoCodec, audioCodec)
	}
	return &Selection{Video: &video, Audio: audio, Extension: extension}, nil
}

// chooseAudio selects the audio track by language, codec and bitrate.
func chooseAudio(formats []youtube.Format, p Preferences) (youtube.Format, error) {
	var audios []youtube.Format
	var languages []string
	for _, format := range formats {
		kind, codec := format.Kind()
		if kind != "audio" || !slices.Contains([]string{"aac", "opus"}, codec) {
			continue
		}
		language, original := format.Language()
		if language != "" && !slices.Contains(languages, language) {
			languages = append(languages, language)
		}
		switch {
		case p.Language == "" && !original, p.Language != "" && !MatchLanguage(p.Language, language):
		case p.AudioItag != 0 && format.Itag != p.AudioItag:
		case p.AudioItag == 0 && (!slices.Contains(p.AudioCodecs, codec) || !accepts(p.Container, codec)):
		default:
			audios = append(audios, format)
		}
	}
	if len(audios) == 0 {
		if p.Language != "" && !slices.ContainsFunc(languages, func(code string) bool { return MatchLanguage(p.Language, code) }) {
			slices.Sort(languages)
			if len(languages) == 0 {
				return youtube.Format{}, errors.New(errors.LanguageNotFound, "audio language %s is not available: video has only the original audio", p.Language)
			}
			return youtube.Format{}, errors.New(errors.LanguageNotFound, "audio language %s is not available: video has %s", p.Language, strings.Join(languages, ", "))
		}
		if p.AudioItag != 0 {
			return youtube.Format{}, errors.New(errors.FormatNotFound, "audio format %d is not available", p.AudioItag)
		}
		return youtube.Format{}, errors.New(errors.FormatNotFound, "no audio format has codec %s and container %s", strings.Join(p.AudioCodecs, " or "), p.Container)
	}
	return slices.MaxFunc(audios, func(a, b youtube.Format) int {
		first, _ := a.Language()
		second, _ := b.Language()
		_, firstCodec := a.Kind()
		_, secondCodec := b.Kind()
		return cmp.Or(
			compareBool(strings.EqualFold(first, p.Language), strings.EqualFold(second, p.Language)),
			compareBool(!a.IsDrc && !a.IsVoiceBoost, !b.IsDrc && !b.IsVoiceBoost),
			cmp.Compare(slices.Index(p.AudioCodecs, secondCodec), slices.Index(p.AudioCodecs, firstCodec)),
			cmp.Compare(a.Bitrate, b.Bitrate),
		)
	}), nil
}

// Height returns the shorter side of a video format, so a vertical 720p video has height 720.
func Height(format youtube.Format) int { return min(format.Width, format.Height) }

// MatchLanguage reports whether a wanted code, such as pt or pt-BR, covers an available code.
func MatchLanguage(wanted, available string) bool {
	return strings.EqualFold(wanted, available) ||
		len(available) > len(wanted) && available[len(wanted)] == '-' && strings.EqualFold(wanted, available[:len(wanted)])
}

// accepts reports whether a container holds a codec.
func accepts(container, codec string) bool {
	return container == "auto" || slices.Contains(containers[container], codec)
}

// compareBool orders false before true.
func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}
