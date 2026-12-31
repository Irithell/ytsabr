package youtube

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/sabr"
)

// Access identifies who requests playback data, an anonymous visitor or the account, and whether only IPv4 is used.
type Access struct {
	Visitor string
	Account bool
	IPv4    bool
}

// Video describes a video.
type Video struct {
	ID              string `json:"id"`
	URL             string `json:"url"`
	Title           string `json:"title"`
	Author          string `json:"author"`
	DurationSeconds int    `json:"duration_seconds"`
	Thumbnail       string `json:"thumbnail"`
	IsLive          bool   `json:"is_live"`
	// ViewCount is nil when it is unknown, as in playlists. PublishedText only exists in searches, such as 2 days ago.
	ViewCount     *int64 `json:"view_count"`
	PublishedText string `json:"published_text,omitempty"`
}

// Details is the part of a video description that searches and playlists do not have.
type Details struct {
	ChannelID   string   `json:"channel_id"`
	Description string   `json:"description"`
	Keywords    []string `json:"keywords"`
}

// Subtitle describes one subtitle track.
type Subtitle struct {
	Language  string `json:"language"`
	Name      string `json:"name"`
	Automatic bool   `json:"automatic"`
	address   string
}

// Format is one adaptive format of a video.
type Format struct {
	Itag          int     `json:"itag"`
	MimeType      string  `json:"mimeType"`
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	FPS           int     `json:"fps"`
	Bitrate       int     `json:"bitrate"`
	LastModified  uint64  `json:"lastModified,string"`
	ContentLength int64   `json:"contentLength,string"`
	Xtags         string  `json:"xtags"`
	IsDrc         bool    `json:"isDrc"`
	IsVoiceBoost  bool    `json:"isVb"`
	AudioChannels int     `json:"audioChannels"`
	ColorInfo     colors  `json:"colorInfo"`
	AudioTrack    *speech `json:"audioTrack"`
}

// colors holds the transfer function of a video format.
type colors struct {
	Transfer string `json:"transferCharacteristics"`
}

// speech identifies the language of an audio format.
type speech struct {
	ID        string `json:"id"`
	Name      string `json:"displayName"`
	IsDefault bool   `json:"audioIsDefault"`
}

// Player is the playback data of a video.
type Player struct {
	Video     Video
	Details   Details
	Formats   []Format
	Subtitles []Subtitle
	Client    sabr.Client
	source    sabr.Source
	// script is set when the streaming address needs the player script.
	script bool
	api    *API
	access Access
}

// playerResponse is the used part of the player response.
type playerResponse struct {
	PlayabilityStatus struct {
		Status  string `json:"status"`
		Reason  string `json:"reason"`
		AgeGate int    `json:"desktopLegacyAgeGateReason"`
		// Messages explains a private video. A blocked session has none.
		Messages []string `json:"messages"`
	} `json:"playabilityStatus"`
	StreamingData struct {
		URL     string   `json:"serverAbrStreamingUrl"`
		Formats []Format `json:"adaptiveFormats"`
	} `json:"streamingData"`
	PlayerConfig struct {
		MediaCommonConfig struct {
			MediaUstreamerRequestConfig struct {
				Config string `json:"videoPlaybackUstreamerConfig"`
			} `json:"mediaUstreamerRequestConfig"`
		} `json:"mediaCommonConfig"`
	} `json:"playerConfig"`
	Captions struct {
		Renderer struct {
			Tracks []struct {
				BaseURL  string `json:"baseUrl"`
				Name     any    `json:"name"`
				Language string `json:"languageCode"`
				Kind     string `json:"kind"`
			} `json:"captionTracks"`
		} `json:"playerCaptionsTracklistRenderer"`
	} `json:"captions"`
	VideoDetails struct {
		ID          string   `json:"videoId"`
		Title       string   `json:"title"`
		Author      string   `json:"author"`
		Seconds     int      `json:"lengthSeconds,string"`
		IsLive      bool     `json:"isLive"`
		ChannelID   string   `json:"channelId"`
		Views       string   `json:"viewCount"`
		Description string   `json:"shortDescription"`
		Keywords    []string `json:"keywords"`
		Thumbnail   struct {
			Thumbnails any `json:"thumbnails"`
		} `json:"thumbnail"`
	} `json:"videoDetails"`
}

// NewVisitor requests an anonymous visitor identifier.
func (a *API) NewVisitor(ctx context.Context) (string, error) { return a.newVisitor(ctx, Access{}) }

// AccountAccess returns the access of the account. The visitor of the account is requested once.
func (a *API) AccountAccess(ctx context.Context) (Access, error) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if a.visitor == "" {
		visitor, err := a.newVisitor(ctx, Access{Account: true})
		if err != nil {
			return Access{}, err
		}
		a.visitor = visitor
	}
	return Access{Visitor: a.visitor, Account: true}, nil
}

// newVisitor requests a visitor identifier, optionally for the account.
func (a *API) newVisitor(ctx context.Context, access Access) (string, error) {
	content, err := a.get(ctx, origin+"/sw.js_data", a.clients.Catalog.UserAgent, access)
	if err != nil {
		return "", err
	}
	var data any
	if err := json.Unmarshal(bytes.TrimPrefix(content, []byte(")]}'")), &data); err != nil {
		return "", errors.New(errors.ResponseInvalid, "session: %v", err)
	}
	visitor := text(dig(data, 0, 2, 0, 0, 13))
	if visitor == "" {
		return "", errors.New(errors.ResponseInvalid, "session has no visitor identifier")
	}
	return visitor, nil
}

// Player requests the playback data of a video.
func (a *API) Player(ctx context.Context, access Access, videoID string) (*Player, error) {
	return a.player(ctx, access, videoID, "")
}

// player requests playback data. A reload token comes from a media server that asked for new data.
func (a *API) player(ctx context.Context, access Access, videoID, reload string) (*Player, error) {
	app := a.clients.Anonymous
	if access.Account {
		app = a.clients.Account
	}
	body := map[string]any{"videoId": videoID, "contentCheckOk": true, "racyCheckOk": true}
	playback := map[string]any{}
	if app.PlayerScript {
		timestamp, err := a.solver.Timestamp(ctx)
		if err != nil {
			return nil, err
		}
		playback["contentPlaybackContext"] = map[string]any{"signatureTimestamp": timestamp, "html5Preference": "HTML5_PREF_WANTS"}
	}
	if reload != "" {
		playback["reloadPlaybackContext"] = map[string]any{"reloadPlaybackParams": map[string]any{"token": reload}}
	}
	if len(playback) > 0 {
		body["playbackContext"] = playback
	}
	var response playerResponse
	if err := a.post(ctx, app, access, "player", body, &response); err != nil {
		return nil, err
	}
	status := response.PlayabilityStatus
	reason := cmp.Or(status.Reason, status.Status, "no status")
	switch {
	case status.Status == "LOGIN_REQUIRED" && access.Account:
		return nil, errors.New(errors.AccountRejected, "%s", reason)
	case status.AgeGate != 0:
		return nil, errors.New(errors.AgeRestricted, "%s", reason)
	case status.Status == "LOGIN_REQUIRED" && len(status.Messages) > 0:
		return nil, errors.New(errors.PrivateVideo, "%s", status.Messages[0])
	case status.Status == "LOGIN_REQUIRED":
		return nil, errors.New(errors.LoginRequired, "%s", reason)
	case status.Status == "ERROR":
		return nil, errors.New(errors.VideoUnavailable, "%s", reason)
	case status.Status != "OK":
		return nil, errors.New(errors.NotPlayable, "%s", reason)
	}
	details := response.VideoDetails
	player := &Player{
		Video: Video{
			ID: details.ID, URL: VideoURL(details.ID), Title: details.Title, Author: details.Author,
			DurationSeconds: details.Seconds, Thumbnail: lastURL(details.Thumbnail.Thumbnails), IsLive: details.IsLive, ViewCount: count(details.Views),
		},
		Details: Details{ChannelID: details.ChannelID, Description: details.Description, Keywords: append([]string{}, details.Keywords...)},
		Formats: response.StreamingData.Formats, Client: app.Client, script: app.PlayerScript, api: a, access: access,
	}
	for _, track := range response.Captions.Renderer.Tracks {
		player.Subtitles = append(player.Subtitles, Subtitle{
			Language: track.Language, Name: text(track.Name), Automatic: track.Kind == "asr", address: track.BaseURL,
		})
	}
	encoded := strings.NewReplacer("-", "+", "_", "/", "=", "").Replace(response.PlayerConfig.MediaCommonConfig.MediaUstreamerRequestConfig.Config)
	config, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New(errors.ResponseInvalid, "streaming configuration: %v", err)
	}
	player.source = sabr.Source{Address: response.StreamingData.URL, Config: config}
	return player, nil
}

// Source returns the streaming address, ready for the media server.
func (p *Player) Source(ctx context.Context) (sabr.Source, error) {
	source := p.source
	if source.Address == "" || len(source.Config) == 0 {
		return source, errors.New(errors.ResponseInvalid, "player response has no streaming address")
	}
	if !p.script {
		return source, nil
	}
	address, err := p.api.solver.Rewrite(ctx, source.Address)
	source.Address = address
	return source, err
}

// Reload requests new playback data with a server token and returns its streaming address.
func (p *Player) Reload(ctx context.Context, token string) (sabr.Source, error) {
	next, err := p.api.player(ctx, p.access, p.Video.ID, token)
	if err != nil {
		return sabr.Source{}, err
	}
	return next.Source(ctx)
}

// ReadSubtitle returns the content of a subtitle track in the srt or vtt format.
func (p *Player) ReadSubtitle(ctx context.Context, subtitle Subtitle, format string) ([]byte, error) {
	address := subtitle.address + "&fmt=" + format
	if strings.HasPrefix(address, "/") {
		address = origin + address
	}
	content, err := p.api.get(ctx, address, p.Client.UserAgent, p.access)
	if err == nil && len(content) == 0 {
		err = errors.New(errors.ResponseInvalid, "subtitle %s is empty", subtitle.Language)
	}
	return content, err
}

// Kind returns the media type and the short codec name of a format, such as video and h264.
func (f Format) Kind() (media, codec string) {
	media, _, _ = strings.Cut(f.MimeType, "/")
	for _, known := range [][2]string{{"avc1", "h264"}, {"vp9", "vp9"}, {"vp09", "vp9"}, {"av01", "av1"}, {"mp4a", "aac"}, {"opus", "opus"}} {
		if strings.Contains(f.MimeType, `codecs="`+known[0]) {
			return media, known[1]
		}
	}
	_, codec, _ = strings.Cut(f.MimeType, `codecs="`)
	return media, strings.TrimSuffix(codec, `"`)
}

// IsHDR reports whether a video format has a high dynamic range.
func (f Format) IsHDR() bool {
	return strings.Contains(f.ColorInfo.Transfer, "SMPTEST2084") || strings.Contains(f.ColorInfo.Transfer, "ARIB_STD_B67")
}

// Language returns the language code of an audio format and whether it is the original audio.
// A video with a single audio has no language code.
func (f Format) Language() (code string, original bool) {
	if f.AudioTrack == nil {
		return "", true
	}
	code, _, _ = strings.Cut(f.AudioTrack.ID, ".")
	return code, f.AudioTrack.IsDefault
}

// Stream returns the identification of the format for the media server.
func (f Format) Stream() sabr.Format {
	stream := sabr.Format{Itag: f.Itag, LastModified: f.LastModified, Xtags: f.Xtags}
	if kind, codec := f.Kind(); kind == "video" {
		stream.Codec, stream.Width, stream.Height, stream.FrameRate, stream.Bitrate, stream.HDR = codec, f.Width, f.Height, f.FPS, f.Bitrate, f.IsHDR()
	}
	if f.AudioTrack != nil {
		stream.AudioTrackID = f.AudioTrack.ID
	}
	return stream
}
