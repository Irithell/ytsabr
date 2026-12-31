package sabr

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Irithell/ytsabr/internal/errors"
)

// ErrRejected reports that the server does not trust the session.
var ErrRejected = errors.New(errors.SessionRejected, "stream attestation required")

// errReload reports that the server requires a new player response.
var errReload = errors.New(errors.StreamFailed, "server requested a new player response")

// maxReloads is the number of new player responses accepted for one download.
const maxReloads = 3

// Format identifies one media format.
type Format struct {
	Itag         int
	LastModified uint64
	Xtags        string
	AudioTrackID string
	// The next fields describe a video.
	Codec     string
	Width     int
	Height    int
	FrameRate int
	Bitrate   int
	HDR       bool
}

// videoCodecs lists the codec numbers of the protocol.
var videoCodecs = map[string]uint64{"h264": 2, "vp9": 4, "av1": 8}

// capabilities declares that the client plays exactly this video format.
// Without it the server offers only the HDR formats of an HDR video and refuses the others.
func (f Format) capabilities() message {
	video := message(nil).integer(1, videoCodecs[f.Codec]).integer(2, 1).integer(3, uint64(f.Height)).integer(4, uint64(f.Width)).
		integer(11, uint64(f.FrameRate)).integer(12, uint64(f.Bitrate))
	if !f.HDR {
		return message(nil).bytes(1, video)
	}
	return message(nil).bytes(1, video.integer(15, 1)).integer(5, 3)
}

// Client identifies the YouTube application that requested the player response.
type Client struct {
	ID          int    `json:"id"`
	Version     string `json:"version"`
	OSName      string `json:"os_name"`
	OSVersion   string `json:"os_version"`
	DeviceMake  string `json:"device_make"`
	DeviceModel string `json:"device_model"`
	UserAgent   string `json:"user_agent"`
}

// Track connects a format to the destination of its content.
type Track struct {
	Format Format
	Output io.Writer
	// State continues an earlier download and changes with every written segment. Nil starts at the beginning.
	State *State
}

// State is the position of a track after its last complete segment.
type State struct {
	ID          []byte `json:"id"`
	First       int64  `json:"first"`
	Last        int64  `json:"last"`
	End         int64  `json:"end"`
	StartMs     int64  `json:"start_ms"`
	UntilMs     int64  `json:"until_ms"`
	Started     bool   `json:"started"`
	Initialized bool   `json:"initialized"`
	Bytes       int64  `json:"bytes"`
}

// Source is the streaming address of a player response and its opaque configuration.
type Source struct {
	Address string
	Config  []byte
}

// Options describes one download. Video is nil for an audio download.
type Options struct {
	HTTP    *http.Client
	Client  Client
	VideoID string
	Source  Source
	Video   *Track
	Audio   Track
	// Reload requests a new player response with the token sent by the server.
	Reload func(ctx context.Context, token string) (Source, error)
}

// Download writes every track of the options to its output.
func Download(ctx context.Context, options Options) error {
	s := &stream{Options: options, contexts: map[int64][]byte{}, active: map[int64]bool{}}
	if options.Video != nil {
		s.tracks = append(s.tracks, newTrack(*options.Video))
	}
	s.tracks = append(s.tracks, newTrack(options.Audio))
	return s.run(ctx)
}

// id encodes the format identifier.
func (f Format) id() message {
	return message(nil).integer(1, uint64(f.Itag)).integer(2, f.LastModified).text(3, f.Xtags)
}

// track is a format being downloaded.
type track struct {
	Format Format
	Output io.Writer
	*State
}

// newTrack returns a track at its saved position.
func newTrack(t Track) *track {
	if t.State == nil {
		t.State = &State{}
	}
	return &track{t.Format, t.Output, t.State}
}

// write appends content to the output.
func (t *track) write(content []byte) error {
	if _, err := t.Output.Write(content); err != nil {
		return errors.New(errors.FileIO, "%v", err)
	}
	t.Bytes += int64(len(content))
	return nil
}

// segment is a media segment being received.
type segment struct {
	track   *track
	header  fields
	content []byte
}

// stream downloads the tracks of one video over SABR. The audio track is always the last one.
type stream struct {
	Options
	tracks    []*track
	token     string
	began     time.Time
	bandwidth int64
	cookie    []byte
	backoff   time.Duration
	contexts  map[int64][]byte
	active    map[int64]bool
	number    int
}

// run requests segments until every track is complete.
func (s *stream) run(ctx context.Context) error {
	s.began = time.Now()
	failures, idle, reloads := 0, 0, 0
	for !s.complete() {
		if err := wait(ctx, s.backoff); err != nil {
			return err
		}
		s.backoff = 0
		before := s.position()
		err := s.request(ctx)
		if s.position() > before {
			failures, idle = 0, 0
		}
		switch {
		case err == ErrRejected || ctx.Err() != nil:
			return err
		case err == errReload:
			if reloads++; reloads > maxReloads {
				return err
			}
			source, err := s.Reload(ctx, s.token)
			if err != nil {
				return err
			}
			s.Source = source
			clear(s.contexts)
			clear(s.active)
		case err != nil:
			if failures++; failures > 3 {
				return err
			}
			s.backoff = time.Duration(failures) * 500 * time.Millisecond
		case s.position() == before:
			if idle++; idle > 10 {
				return errors.New(errors.StreamFailed, "server sent no new segments")
			}
		}
	}
	return nil
}

// complete reports whether every track is complete.
func (s *stream) complete() bool {
	return !slices.ContainsFunc(s.tracks, func(t *track) bool { return t.End == 0 || t.Last < t.End })
}

// position returns the sum of the last segment numbers, which grows with every written segment.
func (s *stream) position() (sum int64) {
	for _, track := range s.tracks {
		sum += track.Last
	}
	return sum
}

// wait pauses for a duration or until the context ends.
func wait(ctx context.Context, duration time.Duration) error {
	select {
	case <-time.After(duration):
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// body encodes the streaming request.
func (s *stream) body() message {
	elapsed := uint64(time.Since(s.began).Milliseconds())
	audio, player := s.tracks[len(s.tracks)-1], s.tracks[0].UntilMs
	for _, track := range s.tracks {
		player = min(player, track.UntilMs)
	}
	state := message(nil).integer(23, uint64(s.bandwidth)).integer(28, uint64(player)).integer(29, elapsed).
		integer(34, 2).integer(36, elapsed).integer(39, elapsed)
	if len(s.tracks) == 1 {
		state = state.integer(40, 1) // Audio only.
	} else {
		state = state.integer(21, uint64(s.tracks[0].Format.Height)).bytes(38, s.tracks[0].Format.capabilities()).integer(40, 0)
	}
	if audio.Format.AudioTrackID != "" {
		state = state.text(69, audio.Format.AudioTrackID)
	}
	request := message(nil).bytes(1, state.integer(71, 1))
	for _, track := range s.tracks {
		if track.ID != nil {
			request = request.bytes(2, track.ID)
		}
	}
	for _, track := range s.tracks {
		if track.Started {
			start, duration := uint64(track.StartMs), uint64(track.UntilMs-track.StartMs)
			request = request.bytes(3, message(nil).bytes(1, track.ID).integer(2, start).integer(3, duration).
				integer(4, uint64(track.First)).integer(5, uint64(track.Last)).
				bytes(6, message(nil).integer(1, start).integer(2, duration).integer(3, 1000)))
		}
	}
	client := message(nil).text(12, s.Client.DeviceMake).text(13, s.Client.DeviceModel).integer(16, uint64(s.Client.ID)).
		text(17, s.Client.Version).text(18, s.Client.OSName).text(19, s.Client.OSVersion)
	streamer := message(nil).bytes(1, client)
	if s.cookie != nil {
		streamer = streamer.bytes(3, s.cookie)
	}
	for kind, value := range s.contexts {
		if s.active[kind] {
			streamer = streamer.bytes(5, message(nil).integer(1, uint64(kind)).bytes(2, value))
		} else {
			streamer = streamer.integer(6, uint64(kind))
		}
	}
	request = request.bytes(5, s.Source.Config).bytes(16, audio.Format.id()).bytes(19, streamer)
	if len(s.tracks) > 1 {
		request = request.bytes(17, s.tracks[0].Format.id())
	}
	return request
}

// request sends one streaming request and processes the response parts as they arrive.
func (s *stream) request(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	address, err := withNumber(s.Source.Address, s.number)
	if err != nil {
		return err
	}
	s.number++
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(s.body()))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/x-protobuf")
	request.Header.Set("Accept", "application/vnd.yt-ump")
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("User-Agent", s.Client.UserAgent)
	response, err := s.HTTP.Do(request)
	if err != nil {
		return errors.Network(parent, err)
	}
	defer response.Body.Close()
	if kind := response.Header.Get("Content-Type"); response.StatusCode != http.StatusOK || kind != "application/vnd.yt-ump" {
		return errors.New(errors.RequestFailed, "stream returned status %d, content type %q", response.StatusCode, kind)
	}
	reader := bufio.NewReaderSize(response.Body, 64<<10)
	segments := map[int64]*segment{}
	started, received := time.Now(), 0
	for {
		kind, payload, err := readPart(reader)
		if err == io.EOF {
			if elapsed := time.Since(started).Seconds(); elapsed > 0 {
				s.bandwidth = int64(float64(received) / elapsed)
			}
			return nil
		}
		if err != nil {
			return errors.Network(parent, err)
		}
		received += len(payload)
		if err := s.part(kind, payload, segments); err != nil {
			return err
		}
	}
}

// part processes one UMP part.
func (s *stream) part(kind int, payload []byte, segments map[int64]*segment) error {
	if kind == 21 || kind == 22 {
		return s.media(kind, payload, segments)
	}
	if kind != 20 && kind != 35 && (kind < 42 || kind > 46) && (kind < 57 || kind > 59) {
		return nil
	}
	data, err := decode(payload)
	if err != nil {
		return err
	}
	switch kind {
	case 20: // Media header.
		if string(data.bytes[2]) != s.VideoID {
			return nil
		}
		for _, track := range s.tracks {
			if int64(track.Format.Itag) == data.integer(3) && track.Format.Xtags == string(data.bytes[5]) {
				segments[data.integer(1)] = &segment{track: track, header: data, content: make([]byte, 0, max(0, min(data.integer(14), maxPart)))}
			}
		}
	case 35: // Next request policy.
		s.cookie = data.bytes[7]
		s.backoff = time.Duration(data.integer(4)) * time.Millisecond
	case 42: // Format initialization.
		id, err := decode(data.bytes[2])
		if err != nil {
			return err
		}
		for _, track := range s.tracks {
			if string(data.bytes[1]) == s.VideoID && int64(track.Format.Itag) == id.integer(1) && track.Format.Xtags == string(id.bytes[3]) {
				track.ID, track.End = data.bytes[2], data.integer(4)
			}
		}
	case 43: // Redirect.
		if address := string(data.bytes[1]); strings.HasPrefix(address, "https://") {
			s.Source.Address = address
		}
	case 44: // Server error.
		return errors.New(errors.StreamFailed, "server error %s %d", data.bytes[1], data.integer(2))
	case 46: // Player reload.
		parameters, err := decode(data.bytes[1])
		if err != nil {
			return err
		}
		s.token = string(parameters.bytes[1])
		return errReload
	case 57: // Context update.
		context := data.integer(1)
		if _, known := s.contexts[context]; len(data.bytes[3]) > 0 && (!known || data.integer(5) != 2) {
			s.contexts[context] = data.bytes[3]
			if data.integer(4) != 0 {
				s.active[context] = true
			}
		}
	case 58: // Attestation status.
		if data.integer(1) > 1 {
			return ErrRejected
		}
	case 59: // Context sending policy.
		for _, context := range data.integers[1] {
			s.active[int64(context)] = true
		}
		for _, context := range data.integers[2] {
			delete(s.active, int64(context))
		}
		for _, context := range data.integers[3] {
			delete(s.contexts, int64(context))
		}
	}
	return nil
}

// media appends segment data and writes a segment once it is complete.
func (s *stream) media(kind int, payload []byte, segments map[int64]*segment) error {
	if len(payload) == 0 {
		return errMalformed
	}
	id := int64(payload[0])
	current := segments[id]
	if current == nil {
		return nil
	}
	if kind == 21 {
		current.content = append(current.content, payload[1:]...)
		return nil
	}
	delete(segments, id)
	track, header := current.track, current.header
	if length := header.integer(14); length > 0 && length != int64(len(current.content)) {
		return errors.New(errors.StreamFailed, "segment has %d of %d bytes", len(current.content), length)
	}
	if header.integer(8) != 0 {
		if track.Initialized {
			return nil
		}
		track.Initialized = true
		return track.write(current.content)
	}
	number := header.integer(9)
	if track.Started && number <= track.Last {
		return nil
	}
	if track.Started && number != track.Last+1 {
		return errors.New(errors.StreamFailed, "segment %d after %d", number, track.Last)
	}
	start, duration, err := timing(header)
	if err != nil {
		return err
	}
	if err := track.write(current.content); err != nil {
		return err
	}
	if !track.Started {
		track.Started, track.First, track.StartMs = true, number, start
	}
	track.Last, track.UntilMs = number, start+duration
	return nil
}

// timing returns the start and duration of a segment in milliseconds.
func timing(header fields) (start, duration int64, err error) {
	start, duration = header.integer(11), header.integer(12)
	if span := header.bytes[15]; span != nil && (start == 0 || duration == 0) {
		ticks, err := decode(span)
		if err != nil {
			return 0, 0, err
		}
		if scale := ticks.integer(3); scale > 0 {
			if start == 0 {
				start = ticks.integer(1) * 1000 / scale
			}
			if duration == 0 {
				duration = (ticks.integer(2)*1000 + scale - 1) / scale
			}
		}
	}
	return start, duration, nil
}

// withNumber writes the request number into the streaming address.
func withNumber(address string, number int) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return "", errors.New(errors.StreamFailed, "%v", err)
	}
	query := parsed.Query()
	query.Set("rn", strconv.Itoa(number))
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
