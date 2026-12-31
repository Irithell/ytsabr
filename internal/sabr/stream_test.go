package sabr

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// part encodes one UMP part with a four-byte size.
func part(kind byte, payload []byte) []byte {
	data := binary.LittleEndian.AppendUint32([]byte{kind, 0xf0}, uint32(len(payload)))
	return append(data, payload...)
}

// chunk encodes a complete media segment. Number zero is the initialization segment.
func chunk(itag, number int, content string) []byte {
	header := message(nil).integer(1, uint64(itag)).text(2, "video").integer(3, uint64(itag)).integer(14, uint64(len(content)))
	if number == 0 {
		header = header.integer(8, 1)
	} else {
		header = header.integer(9, uint64(number)).integer(11, uint64(number-1)*1000).integer(12, 1000)
	}
	id := []byte{byte(itag)}
	return bytes.Join([][]byte{part(20, header), part(21, append(id, content...)), part(22, id)}, nil)
}

// start encodes the initialization of both formats with two segments each.
func start() []byte {
	var data []byte
	for _, itag := range []uint64{1, 2} {
		data = append(data, part(42, message(nil).text(1, "video").bytes(2, message(nil).integer(1, itag)).integer(4, 2))...)
		data = append(data, chunk(int(itag), 0, "i")...)
	}
	return data
}

// play runs a stream against scripted responses and returns the written tracks and the received requests.
func play(t *testing.T, script ...[]byte) (tracks [2]string, requests []fields, err error) {
	t.Helper()
	return resume(t, &[2]State{}, script...)
}

// resume is play from saved positions, which change with the written segments.
func resume(t *testing.T, states *[2]State, script ...[]byte) (tracks [2]string, requests []fields, err error) {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		decoded, err := decode(body)
		if err != nil {
			t.Error(err)
		}
		index := len(requests)
		requests = append(requests, decoded)
		w.Header().Set("Content-Type", "application/vnd.yt-ump")
		if index < len(script) {
			w.Write(script[index])
		}
	}))
	defer server.Close()
	var outputs [2]bytes.Buffer
	options := Options{
		HTTP: server.Client(), VideoID: "video", Source: Source{server.URL, []byte("first")},
		Video: &Track{Format{Itag: 1}, &outputs[0], &states[0]}, Audio: Track{Format{Itag: 2}, &outputs[1], &states[1]},
		Reload: func(_ context.Context, token string) (Source, error) {
			return Source{server.URL, []byte("reloaded " + token)}, nil
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = Download(ctx, options)
	return [2]string{outputs[0].String(), outputs[1].String()}, requests, err
}

// TestStream checks complete downloads after each recoverable event.
func TestStream(t *testing.T) {
	first := bytes.Join([][]byte{start(), chunk(1, 1, "A"), chunk(2, 1, "a")}, nil)
	second := append(chunk(1, 2, "B"), chunk(2, 2, "b")...)
	reload := part(46, message(nil).bytes(1, message(nil).text(1, "token")))
	cases := map[string][][]byte{
		"two responses":     {first, second},
		"repeated segments": {first, append(append(chunk(1, 1, "A"), chunk(2, 1, "a")...), second...)},
		"cut segment":       {first, second[:len(second)-4], second},
		"empty response":    {first, nil, second},
		"reload":            {first, reload, second},
		"accepted status":   {append(part(58, message(nil).integer(1, 1)), first...), second},
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			tracks, requests, err := play(t, script...)
			if err != nil || tracks != [2]string{"iAB", "iab"} {
				t.Fatalf("tracks = %q, error = %v", tracks, err)
			}
			if name == "reload" && string(requests[2].bytes[5]) != "reloaded token" {
				t.Errorf("configuration after reload = %q", requests[2].bytes[5])
			}
			state, err := decode(requests[1].bytes[1])
			if err != nil || state.integer(28) != 1000 {
				t.Errorf("player time = %d, error = %v", state.integer(28), err)
			}
		})
	}
}

// TestCapabilities checks that a request declares the chosen video format, and high dynamic range only when it has it.
func TestCapabilities(t *testing.T) {
	for _, hdr := range []bool{false, true} {
		s := &stream{tracks: []*track{newTrack(Track{Format: Format{Itag: 1, Codec: "vp9", Width: 854, Height: 480, FrameRate: 30, HDR: hdr}}), newTrack(Track{Format: Format{Itag: 2}})}}
		request, err := decode(s.body())
		if err != nil {
			t.Fatal(err)
		}
		state, _ := decode(request.bytes[1])
		declared, _ := decode(state.bytes[38])
		video, _ := decode(declared.bytes[1])
		if video.integer(1) != 4 || video.integer(3) != 480 || video.integer(4) != 854 || video.integer(11) != 30 || (video.integer(15) == 1) != hdr || (declared.integer(5) == 3) != hdr {
			t.Errorf("HDR %t declared %v and %v", hdr, declared.integers, video.integers)
		}
	}
}

// TestResume checks that another session continues after the last complete segment, although the server sends the initialization again.
func TestResume(t *testing.T) {
	var states [2]State
	first := bytes.Join([][]byte{start(), chunk(1, 1, "A"), chunk(2, 1, "a"), part(58, message(nil).integer(1, 2))}, nil)
	tracks, _, err := resume(t, &states, first)
	if err != ErrRejected || tracks != [2]string{"iA", "ia"} || states[0].Bytes != 2 || states[1].Last != 1 {
		t.Fatalf("tracks = %q, states = %+v, error = %v", tracks, states, err)
	}
	second := bytes.Join([][]byte{start(), chunk(1, 1, "A"), chunk(1, 2, "B"), chunk(2, 2, "b")}, nil)
	tracks, requests, err := resume(t, &states, second)
	if err != nil || tracks != [2]string{"B", "b"} || states[0].Bytes != 3 {
		t.Fatalf("tracks = %q, states = %+v, error = %v", tracks, states, err)
	}
	if state, err := decode(requests[0].bytes[1]); err != nil || state.integer(28) != 1000 || requests[0].bytes[3] == nil {
		t.Errorf("player time = %d, error = %v", state.integer(28), err)
	}
	if _, requests, err = resume(t, &states); err != nil || len(requests) != 0 {
		t.Errorf("complete tracks sent %d requests, error = %v", len(requests), err)
	}
}

// TestStreamFailure checks the errors that stop a download.
func TestStreamFailure(t *testing.T) {
	reload := part(46, message(nil).bytes(1, message(nil).text(1, "token")))
	cases := map[string]struct {
		want   string
		script [][]byte
	}{
		"rejected":       {"attestation", [][]byte{part(58, message(nil).integer(1, 2))}},
		"stalled":        {"no new segments", nil},
		"endless reload": {"new player response", [][]byte{reload, reload, reload, reload, reload}},
		"gap":            {"segment 3 after 1", repeat(append(append(start(), chunk(1, 1, "A")...), chunk(1, 3, "C")...), 6)},
		"server error":   {"server error bad 7", repeat(part(44, message(nil).text(1, "bad").integer(2, 7)), 6)},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, err := play(t, test.script...)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v; want %s", err, test.want)
			}
		})
	}
}

// repeat returns the same response several times.
func repeat(data []byte, count int) (list [][]byte) {
	for range count {
		list = append(list, data)
	}
	return list
}
