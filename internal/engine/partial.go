package engine

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ytsabr/internal/errors"
	"ytsabr/internal/media"
	"ytsabr/internal/sabr"
)

const (
	// workPrefix starts the name of every directory created next to the files of a download.
	workPrefix = ".ytsabr-"
	// partialAge is the time after which an abandoned directory is removed.
	partialAge = 24 * time.Hour
)

// savedTrack is the format and the position of an incomplete track.
type savedTrack struct {
	Format sabr.Format `json:"format"`
	State  sabr.State  `json:"state"`
}

// partial holds the tracks of a download, so that another session or a later operation continues them.
type partial struct {
	directory string
	kept      string
	tracks    map[string]*savedTrack
}

// openPartial moves the tracks kept by an earlier operation to a new directory, or creates it empty.
// The move gives them to one operation only, also between processes.
func openPartial(output, directory, videoID string, preferences media.Preferences) (*partial, error) {
	key := sha256.Sum256(fmt.Appendf(nil, "%+v", preferences))
	p := &partial{directory: directory, kept: filepath.Join(output, fmt.Sprintf("%spartial-%s-%x", workPrefix, videoID, key[:6])), tracks: map[string]*savedTrack{}}
	if os.Rename(p.kept, directory) == nil {
		data, err := os.ReadFile(p.path("state.json"))
		os.Remove(p.path("state.json"))
		if err == nil && json.Unmarshal(data, &p.tracks) == nil && p.tracks != nil {
			return p, nil
		}
		p.tracks = map[string]*savedTrack{}
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, errors.New(errors.FileIO, "%v", err)
	}
	return p, nil
}

// path returns the path of a file of the directory.
func (p *partial) path(name string) string { return filepath.Join(p.directory, name) }

// open returns the file of a track at its last complete segment. A track of another format starts again.
func (p *partial) open(name string, format sabr.Format) (*os.File, *sabr.State, error) {
	file, err := os.OpenFile(p.path(name), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, nil, errors.New(errors.FileIO, "%v", err)
	}
	info, err := file.Stat()
	if err == nil {
		if track := p.tracks[name]; track == nil || track.Format != format || track.State.Bytes > info.Size() {
			p.tracks[name] = &savedTrack{Format: format}
		}
		err = file.Truncate(p.tracks[name].State.Bytes)
	}
	if err == nil {
		_, err = file.Seek(0, io.SeekEnd)
	}
	if err != nil {
		file.Close()
		return nil, nil, errors.New(errors.FileIO, "%v", err)
	}
	return file, &p.tracks[name].State, nil
}

// bytes returns the size of the complete segments.
func (p *partial) bytes() (sum int64) {
	for _, track := range p.tracks {
		sum += track.State.Bytes
	}
	return sum
}

// discard makes every track start again.
func (p *partial) discard() { clear(p.tracks) }

// keep saves the tracks for a later operation. A failure only loses the saved content.
func (p *partial) keep() {
	if p.bytes() == 0 {
		return
	}
	data, err := json.Marshal(p.tracks)
	if err == nil {
		err = os.WriteFile(p.path("state.json"), data, 0o644)
	}
	if err == nil && os.RemoveAll(p.kept) == nil {
		os.Rename(p.directory, p.kept)
	}
}

// removeAbandoned removes the directories of downloads that ended long ago without a new attempt.
func removeAbandoned(output string) {
	entries, _ := os.ReadDir(output)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), workPrefix) {
			continue
		}
		if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > partialAge {
			os.RemoveAll(filepath.Join(output, entry.Name()))
		}
	}
}
