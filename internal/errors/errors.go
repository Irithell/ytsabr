// Package errors defines the error codes returned by every command.
package errors

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
)

// Code identifies an error condition in JSON responses.
type Code string

// Error codes.
const (
	InvalidConfig       Code = "ERR_INVALID_CONFIG"
	InvalidRequest      Code = "ERR_INVALID_REQUEST"
	DependencyMissing   Code = "ERR_DEPENDENCY_MISSING"
	CookiesInvalid      Code = "ERR_COOKIES_INVALID"
	AccountRejected     Code = "ERR_ACCOUNT_REJECTED"
	LoginRequired       Code = "ERR_LOGIN_REQUIRED"
	SessionRejected     Code = "ERR_SESSION_REJECTED"
	AgeRestricted       Code = "ERR_AGE_RESTRICTED"
	PrivateVideo        Code = "ERR_PRIVATE_VIDEO"
	NotPlayable         Code = "ERR_NOT_PLAYABLE"
	VideoUnavailable    Code = "ERR_VIDEO_UNAVAILABLE"
	LiveNotSupported    Code = "ERR_LIVE_NOT_SUPPORTED"
	NoResults           Code = "ERR_NO_RESULTS"
	DurationLimit       Code = "ERR_DURATION_LIMIT"
	SizeLimit           Code = "ERR_SIZE_LIMIT"
	PlaylistUnavailable Code = "ERR_PLAYLIST_UNAVAILABLE"
	FormatNotFound      Code = "ERR_FORMAT_NOT_FOUND"
	LanguageNotFound    Code = "ERR_LANGUAGE_NOT_FOUND"
	SubtitleNotFound    Code = "ERR_SUBTITLE_NOT_FOUND"
	StreamFailed        Code = "ERR_STREAM_FAILED"
	PlayerScript        Code = "ERR_PLAYER_SCRIPT"
	ResponseInvalid     Code = "ERR_RESPONSE_INVALID"
	RequestFailed       Code = "ERR_REQUEST_FAILED"
	RateLimited         Code = "ERR_RATE_LIMITED"
	NetworkFailed       Code = "ERR_NETWORK_FAILED"
	FFmpegFailed        Code = "ERR_FFMPEG_FAILED"
	OutputExists        Code = "ERR_OUTPUT_EXISTS"
	FileIO              Code = "ERR_FILE_IO"
	Timeout             Code = "ERR_TIMEOUT"
	Canceled            Code = "ERR_CANCELED"
	ShuttingDown        Code = "ERR_SHUTTING_DOWN"
	Internal            Code = "ERR_INTERNAL"
)

// Error pairs a code with a message.
type Error struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
}

// Error formats e as "CODE: message".
func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// New returns an error with a code and a formatted message.
func New(code Code, format string, values ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, values...)}
}

// Is reports whether err has the given code.
func Is(err error, code Code) bool {
	var known *Error
	return errors.As(err, &known) && known.Code == code
}

// Network returns the error of a failed request. An ended context has priority, and the message has the host without
// the rest of the address, which can hold session data. A time limit of the request itself is a network failure.
func Network(ctx context.Context, err error) error {
	var known *Error
	var request *url.Error
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &known):
		return known
	case errors.As(err, &request):
		if address, parseErr := url.Parse(request.URL); parseErr == nil {
			return New(NetworkFailed, "%s: %v", address.Hostname(), request.Err)
		}
		err = request.Err
	}
	return New(NetworkFailed, "%v", err)
}

// From converts any error to an error with a code.
func From(err error) *Error {
	var known *Error
	var network net.Error
	var path *fs.PathError
	switch {
	case errors.As(err, &known):
		return known
	case errors.Is(err, context.DeadlineExceeded):
		return New(Timeout, "time limit reached")
	case errors.Is(err, context.Canceled):
		return New(Canceled, "operation canceled")
	case errors.As(err, &path):
		return New(FileIO, "%v", err)
	case errors.As(err, &network):
		return New(NetworkFailed, "%v", err)
	}
	return New(Internal, "%v", err)
}
