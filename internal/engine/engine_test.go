package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/media"
	"github.com/Irithell/ytsabr/internal/sabr"
	"github.com/Irithell/ytsabr/internal/session"
	"github.com/Irithell/ytsabr/internal/youtube"
)

// TestWithSession checks which failures change the session and which sessions stay saved.
func TestWithSession(t *testing.T) {
	failures := map[string]errors.Code{"rejected": errors.SessionRejected, "blocked": errors.LoginRequired, "unavailable": errors.VideoUnavailable}
	for name, test := range map[string]struct {
		saved, fresh []string
		tried, code  string
	}{
		"saved session":        {[]string{"good"}, nil, "[good]", ""},
		"replaces rejected":    {[]string{"rejected", "blocked", "good"}, nil, "[rejected good]", ""},
		"replaces blocked":     {[]string{"blocked", "good"}, nil, "[blocked good]", ""},
		"creates when empty":   {nil, []string{"rejected", "good"}, "[rejected good]", ""},
		"blocked new session":  {nil, []string{"blocked", "good"}, "[blocked]", "ERR_LOGIN_REQUIRED"},
		"every saved blocked":  {[]string{"blocked"}, []string{"good"}, "[blocked]", "ERR_LOGIN_REQUIRED"},
		"failure of the video": {[]string{"unavailable", "good"}, nil, "[unavailable]", "ERR_VIDEO_UNAVAILABLE"},
	} {
		t.Run(name, func(t *testing.T) {
			sessions, err := session.Open(filepath.Join(t.TempDir(), "sessions.json"))
			if err != nil {
				t.Fatal(err)
			}
			for _, visitor := range test.saved {
				if err := sessions.Keep(visitor); err != nil {
					t.Fatal(err)
				}
			}
			e := &Engine{sessions: sessions, visitor: func(context.Context) (string, error) {
				visitor := test.fresh[0]
				test.fresh = test.fresh[1:]
				return visitor, nil
			}}
			var tried []string
			err = e.withSession(t.Context(), func(access youtube.Access) error {
				tried = append(tried, access.Visitor)
				if code, failed := failures[access.Visitor]; failed {
					return errors.New(code, "test")
				}
				return nil
			})
			code := ""
			if err != nil {
				code = string(errors.From(err).Code)
			}
			if fmt.Sprint(tried) != test.tried || code != test.code {
				t.Errorf("tried %v with error %v; want %s and %q", tried, err, test.tried, test.code)
			}
			if visitor, _ := sessions.Take([]string{"good", "blocked", "unavailable"}); visitor != "" {
				t.Errorf("session %s stayed saved", visitor)
			}
		})
	}
}

// TestAddressFamily checks that a blocked address changes the family and that the next operation starts with it.
func TestAddressFamily(t *testing.T) {
	sessions, err := session.Open(filepath.Join(t.TempDir(), "sessions.json"))
	if err == nil {
		err = sessions.Keep("saved")
	}
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{sessions: sessions, dual: true}
	var families []bool
	for range 2 {
		if err := e.withSession(t.Context(), func(access youtube.Access) error {
			families = append(families, access.IPv4)
			if !access.IPv4 {
				return errors.New(errors.LoginRequired, "test")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if fmt.Sprint(families) != "[false true true]" {
		t.Errorf("IPv4 use = %v", families)
	}
}

// TestBlockedOperation checks that a block does not delay or refuse the next operations.
func TestBlockedOperation(t *testing.T) {
	sessions, err := session.Open(filepath.Join(t.TempDir(), "sessions.json"))
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{sessions: sessions, visitor: func(context.Context) (string, error) { return "new", nil }}
	blocked := true
	operation := func(youtube.Access) error {
		if blocked {
			return errors.New(errors.LoginRequired, "test")
		}
		return nil
	}
	if err := e.withSession(t.Context(), operation); !errors.Is(err, errors.LoginRequired) {
		t.Errorf("blocked operation returned %v", err)
	}
	blocked = false
	if err := e.withSession(t.Context(), operation); err != nil {
		t.Errorf("operation after the block returned %v", err)
	}
}

// TestPartial checks that kept tracks continue once, at the last complete segment and only with the same format.
func TestPartial(t *testing.T) {
	output, format := t.TempDir(), sabr.Format{Itag: 137}
	attempt := func(name string, preferences media.Preferences) *partial {
		p, err := openPartial(output, filepath.Join(output, name), "video", preferences)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	position := func(p *partial, format sabr.Format) int64 {
		file, state, err := p.open("video", format)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if offset, _ := file.Seek(0, io.SeekCurrent); offset != state.Bytes {
			t.Errorf("file continues at %d, state at %d", offset, state.Bytes)
		}
		return state.Bytes
	}
	first := attempt("first", media.Preferences{MaxHeight: 1080})
	file, state, err := first.open("video", format)
	if err != nil {
		t.Fatal(err)
	}
	file.WriteString("complete and cut")
	file.Close()
	state.Bytes = 8
	first.keep()
	if got := position(attempt("other", media.Preferences{MaxHeight: 720}), format); got != 0 {
		t.Errorf("other preferences continue at %d", got)
	}
	second := attempt("second", media.Preferences{MaxHeight: 1080})
	if got := position(second, format); got != 8 {
		t.Errorf("second attempt continues at %d", got)
	}
	if got := position(attempt("third", media.Preferences{MaxHeight: 1080}), format); got != 0 {
		t.Errorf("simultaneous attempt continues at %d", got)
	}
	if got := position(second, sabr.Format{Itag: 136}); got != 0 {
		t.Errorf("other format continues at %d", got)
	}
}

// TestRemoveAbandoned checks that only old directories of downloads are removed.
func TestRemoveAbandoned(t *testing.T) {
	output := t.TempDir()
	old := time.Now().Add(-partialAge - time.Hour)
	for _, name := range []string{workPrefix + "old", workPrefix + "new", "other"} {
		path := filepath.Join(output, name)
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if name != workPrefix+"new" {
			os.Chtimes(path, old, old)
		}
	}
	removeAbandoned(output)
	if entries, _ := os.ReadDir(output); len(entries) != 2 || entries[0].Name() != workPrefix+"new" {
		t.Errorf("remaining entries = %v", entries)
	}
}

// TestPrepare checks that sessions are used until IPv4 accepts them, that a rejected one is replaced and that prepared sessions are not used again.
func TestPrepare(t *testing.T) {
	sessions, err := session.Open(filepath.Join(t.TempDir(), "sessions.json"))
	if err == nil {
		err = sessions.Keep("saved")
	}
	if err != nil {
		t.Fatal(err)
	}
	created, uses := 0, map[string]int{"saved": 3}
	e := &Engine{sessions: sessions, visitor: func(context.Context) (string, error) {
		created++
		return fmt.Sprint("new-", created), nil
	}}
	run := func() {
		e.prepare(t.Context(), 0, func(visitor string) error {
			if uses[visitor] < 3 {
				return errors.New(errors.LoginRequired, "test")
			}
			return nil
		}, func(visitor string) error {
			if visitor == "new-1" {
				return errors.New(errors.SessionRejected, "test")
			}
			uses[visitor]++
			return nil
		})
	}
	for range 2 {
		run()
		if got := fmt.Sprint(created, uses); got != "3 map[new-2:3 new-3:3 saved:3]" {
			t.Errorf("created sessions and uses = %s", got)
		}
	}
	if visitor, _ := sessions.Take([]string{"saved", "new-2", "new-3"}); visitor != "" {
		t.Errorf("session %s stayed saved", visitor)
	}
}

// TestCheckDuration checks the duration limit of a download.
func TestCheckDuration(t *testing.T) {
	video := youtube.Video{DurationSeconds: 601}
	if err := (DownloadOptions{MaxDuration: 600}).checkDuration(video); !errors.Is(err, errors.DurationLimit) {
		t.Errorf("longer video returned %v", err)
	}
	for _, limit := range []int{0, 601} {
		if err := (DownloadOptions{MaxDuration: limit}).checkDuration(video); err != nil {
			t.Errorf("limit %d returned %v", limit, err)
		}
	}
}

// TestTiming checks that the stages add up to the total.
func TestTiming(t *testing.T) {
	timing := Timing{Search: 300, Waiting: 5, Download: 700, Joining: 90}
	timing.finish(1000 * time.Millisecond)
	if want := (Timing{300, 5, 205, 700, 90, 1300}); timing != want {
		t.Errorf("timing = %+v, want %+v", timing, want)
	}
}

// TestOutput checks how a finished file is moved, returned from memory or replaced by an existing one.
func TestOutput(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "song.m4a")
	finish := func(options DownloadOptions, files *workspace, content string) File {
		t.Helper()
		defer files.close()
		working, err := files.path("main")
		if err == nil {
			err = os.WriteFile(working, []byte(content), 0o644)
		}
		file := output{File{Path: path}, "main"}
		if err == nil {
			err = file.finish(options, files)
		}
		if err != nil {
			t.Fatal(err)
		}
		return file.File
	}
	inMemory := DownloadOptions{InMemory: true}
	if file := finish(inMemory, &workspace{inMemory: true}, "memory"); file.Name != "song.m4a" || file.Path != "" || string(file.Content) != "memory" || existing(path) {
		t.Errorf("file in memory = %+v", file)
	}
	if err := (DownloadOptions{Reuse: true}).available(path); err != nil {
		t.Errorf("missing file returned %v", err)
	}
	if file := finish(DownloadOptions{Reuse: true}, &workspace{directory: directory}, "first"); file.Reused || file.SizeBytes != 5 {
		t.Errorf("first file = %+v", file)
	}
	if file := finish(DownloadOptions{Reuse: true}, &workspace{directory: directory}, "second"); !file.Reused || file.SizeBytes != 5 {
		t.Errorf("existing file = %+v", file)
	}
	for options, exists := range map[*DownloadOptions]bool{{}: true, {Reuse: true}: false, {Overwrite: true}: false, {InMemory: true}: false} {
		if err := options.available(path); errors.Is(err, errors.OutputExists) != exists {
			t.Errorf("options %+v returned %v", *options, err)
		}
	}
	if err := (DownloadOptions{Reuse: true}).available(directory); !errors.Is(err, errors.OutputExists) {
		t.Errorf("directory returned %v", err)
	}
}

// TestMeter checks the reports of a download and the interval between them.
func TestMeter(t *testing.T) {
	var reports []Progress
	m := newMeter(func(progress Progress) { reports = append(reports, progress) }, 6, 4)
	m.start(0)
	m.Write(make([]byte, 6))
	m.last = m.last.Add(-progressInterval)
	m.Write(make([]byte, 3))
	m.Write(make([]byte, 1))
	m.join()
	if want := "[{downloading 0 10} {downloading 9 10} {joining 10 10}]"; fmt.Sprint(reports) != want {
		t.Errorf("reports = %v, want %s", reports, want)
	}
	if total := newMeter(nil, 6, 0, 4).TotalBytes; total != 0 {
		t.Errorf("total with an unknown size = %d", total)
	}
}

// TestSubtitleChoose checks languages, automatic tracks and missing tracks.
func TestSubtitleChoose(t *testing.T) {
	available := []youtube.Subtitle{{Language: "en"}, {Language: "en", Automatic: true}, {Language: "pt-BR"}, {Language: "ja", Automatic: true}}
	for _, test := range []struct {
		languages []string
		automatic bool
		want      string
	}{
		{nil, true, "[]"}, {[]string{"en", "pt"}, true, "[en:false pt-BR:false]"}, {[]string{"all"}, false, "[en:false pt-BR:false]"},
		{[]string{"all"}, true, "[en:false pt-BR:false ja:true]"}, {[]string{"ja"}, true, "[ja:true]"}, {[]string{"ja"}, false, "ERR_SUBTITLE_NOT_FOUND"},
	} {
		chosen, err := SubtitleOptions{Languages: test.languages, Automatic: test.automatic}.choose(available)
		got := []string{}
		for _, subtitle := range chosen {
			got = append(got, fmt.Sprint(subtitle.Language, ":", subtitle.Automatic))
		}
		if err != nil && string(errors.From(err).Code) != test.want || err == nil && fmt.Sprint(got) != test.want {
			t.Errorf("choose(%v, %v) = %v, %v; want %s", test.languages, test.automatic, got, err, test.want)
		}
	}
}
