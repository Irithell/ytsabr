package errors

import (
	"context"
	"io"
	"io/fs"
	"net/url"
	"testing"
)

// TestNetwork checks the code and the message of failed requests.
func TestNetwork(t *testing.T) {
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	request := func(err error) error {
		return &url.Error{Op: "Post", URL: "https://media.example.com/play?ip=secret", Err: err}
	}
	for name, test := range map[string]struct {
		ctx  context.Context
		err  error
		want string
	}{
		"address":          {t.Context(), request(io.ErrUnexpectedEOF), "ERR_NETWORK_FAILED: media.example.com: unexpected EOF"},
		"time of request":  {t.Context(), request(context.DeadlineExceeded), "ERR_NETWORK_FAILED: media.example.com: context deadline exceeded"},
		"cut body":         {t.Context(), io.ErrUnexpectedEOF, "ERR_NETWORK_FAILED: unexpected EOF"},
		"known error":      {t.Context(), New(StreamFailed, "test"), "ERR_STREAM_FAILED: test"},
		"canceled context": {ended, request(context.Canceled), "ERR_CANCELED: operation canceled"},
	} {
		if got := From(Network(test.ctx, test.err)).Error(); got != test.want {
			t.Errorf("%s = %q, want %q", name, got, test.want)
		}
	}
	if got := From(&fs.PathError{Op: "write", Path: "file", Err: fs.ErrPermission}).Code; got != FileIO {
		t.Errorf("file error has code %s", got)
	}
}
