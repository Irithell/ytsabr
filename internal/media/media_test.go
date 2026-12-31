package media

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/youtube"
)

// catalog has vertical, HDR and dubbed formats.
const catalog = `[
	{"itag":137,"mimeType":"video/mp4; codecs=\"avc1.640028\"","width":1920,"height":1080,"fps":30,"bitrate":9},
	{"itag":136,"mimeType":"video/mp4; codecs=\"avc1.4D401F\"","width":720,"height":1280,"fps":30,"bitrate":5},
	{"itag":313,"mimeType":"video/webm; codecs=\"vp9\"","width":3840,"height":2160,"fps":30,"bitrate":20},
	{"itag":337,"mimeType":"video/webm; codecs=\"vp09.02.51\"","width":3840,"height":2160,"fps":30,"bitrate":30,"colorInfo":{"transferCharacteristics":"COLOR_TRANSFER_CHARACTERISTICS_SMPTEST2084"}},
	{"itag":399,"mimeType":"video/mp4; codecs=\"av01.0.08M.08\"","width":1920,"height":1080,"fps":30,"bitrate":4},
	{"itag":140,"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":128,"audioTrack":{"id":"en-US.4","audioIsDefault":true}},
	{"itag":140,"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":130,"audioTrack":{"id":"de.3"}},
	{"itag":140,"mimeType":"audio/mp4; codecs=\"mp4a.40.2\"","bitrate":131,"isDrc":true,"audioTrack":{"id":"en-US.4","audioIsDefault":true}},
	{"itag":251,"mimeType":"audio/webm; codecs=\"opus\"","bitrate":140,"audioTrack":{"id":"en-US.4","audioIsDefault":true}},
	{"itag":251,"mimeType":"audio/webm; codecs=\"opus\"","bitrate":140,"audioTrack":{"id":"pt-BR.3"}}
]`

// TestChoose checks the selection rules and the container of each selection.
func TestChoose(t *testing.T) {
	var formats []youtube.Format
	if err := json.Unmarshal([]byte(catalog), &formats); err != nil {
		t.Fatal(err)
	}
	base := Preferences{MaxHeight: 1080, VideoCodecs: []string{"h264", "vp9", "av1"}, AudioCodecs: []string{"aac", "opus"}, Container: "auto"}
	for name, test := range map[string]struct {
		change       func(*Preferences)
		video, audio int
		result       string
	}{
		"default":            {func(*Preferences) {}, 137, 140, "mp4 en-US"},
		"vertical 720":       {func(p *Preferences) { p.MaxHeight = 720 }, 136, 140, "mp4 en-US"},
		"standard range":     {func(p *Preferences) { p.MaxHeight = 4320 }, 313, 140, "mkv en-US"},
		"opus first":         {func(p *Preferences) { p.MaxHeight = 4320; p.AudioCodecs = []string{"opus", "aac"} }, 313, 251, "webm en-US"},
		"codec order":        {func(p *Preferences) { p.VideoCodecs = []string{"av1", "h264"} }, 399, 140, "mp4 en-US"},
		"webm container":     {func(p *Preferences) { p.Container = "webm" }, 399, 251, "webm en-US"},
		"dubbed":             {func(p *Preferences) { p.Language = "de" }, 137, 140, "mp4 de"},
		"language prefix":    {func(p *Preferences) { p.Language = "pt" }, 137, 251, "mkv pt-BR"},
		"audio":              {func(p *Preferences) { p.AudioOnly = true }, 0, 140, "m4a en-US"},
		"opus audio":         {func(p *Preferences) { p.AudioOnly = true; p.AudioCodecs = []string{"opus"} }, 0, 251, "opus en-US"},
		"exact formats":      {func(p *Preferences) { p.VideoItag = 337; p.AudioItag = 251 }, 337, 251, "webm en-US"},
		"unknown language":   {func(p *Preferences) { p.Language = "fr" }, 0, 0, "ERR_LANGUAGE_NOT_FOUND"},
		"no video":           {func(p *Preferences) { p.MaxHeight = 100 }, 0, 0, "ERR_FORMAT_NOT_FOUND"},
		"container conflict": {func(p *Preferences) { p.Container = "webm"; p.VideoItag = 137 }, 0, 0, "ERR_FORMAT_NOT_FOUND"},
	} {
		t.Run(name, func(t *testing.T) {
			preferences := base
			test.change(&preferences)
			if err := preferences.Validate(); err != nil {
				t.Fatal(err)
			}
			selection, err := Choose(formats, preferences)
			if err != nil {
				if got := string(errors.From(err).Code); got != test.result {
					t.Fatalf("error = %v; want %s", err, test.result)
				}
				return
			}
			video := 0
			if selection.Video != nil {
				video = selection.Video.Itag
			}
			language, _ := selection.Audio.Language()
			if got := selection.Extension + " " + language; video != test.video || selection.Audio.Itag != test.audio || selection.Audio.IsDrc || got != test.result {
				t.Errorf("choose = %d+%d %s; want %d+%d %s", video, selection.Audio.Itag, got, test.video, test.audio, test.result)
			}
		})
	}
}

// TestFileName checks that a title cannot leave the directory or create an invalid name.
func TestFileName(t *testing.T) {
	for title, want := range map[string]string{
		"a/b\\c:d": "a_b_c_d [id]", "../../etc/passwd": "_.._etc_passwd [id]", " .hidden\n": "hidden [id]", "{author}": "{author} [id]",
	} {
		if got := FileName("{title} [{id}]", youtube.Video{ID: "id", Title: title, Author: "x"}, nil); got != want {
			t.Errorf("FileName(%q) = %q; want %q", title, got, want)
		}
	}
	for title, want := range map[string]string{"CON": "_CON", "..": "_", "": "_"} {
		if got := FileName("{title}", youtube.Video{Title: title}, nil); got != want {
			t.Errorf("FileName(%q) = %q; want %q", title, got, want)
		}
	}
	if got := FileName("{title}", youtube.Video{Title: strings.Repeat("é", 300)}, nil); len(got) != maxName || !strings.HasSuffix(got, "é") {
		t.Errorf("long name has %d bytes", len(got))
	}
	if ValidateName("{other}") == nil || ValidateName(" ") == nil || ValidateName("{id}-{height}") != nil {
		t.Error("ValidateName accepted or refused the wrong template")
	}
}
