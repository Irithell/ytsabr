// Package youtube requests metadata, playback data and subtitles from YouTube.
package youtube

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"ytsabr/internal/errors"
	"ytsabr/internal/playerjs"
	"ytsabr/internal/sabr"
)

// maxResponse limits the size of one JSON response.
const maxResponse = 64 << 20

// application is a YouTube client and the identity it sends.
type application struct {
	sabr.Client
	name     string
	platform string
	// language replaces the configured language when it is set.
	language string
}

var (
	// anonymousApp returns streams for sessions without an account and without a player script.
	anonymousApp = application{sabr.Client{
		Name: 101, Version: "1.02", OSName: "visionOS", OSVersion: "26.5.23O471", DeviceMake: "Apple", DeviceModel: "RealityDevice17,1",
		UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_7_3) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15",
	}, "VISIONOS", "MOBILE", ""}
	// accountApp accepts account cookies. Its addresses need the player script, and the server can delay videos with ads.
	accountApp = application{sabr.Client{
		Name: 2, Version: "2.20260205.04.01", OSName: "Android", OSVersion: "15",
		UserAgent: "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36",
	}, "MWEB", "MOBILE", ""}
	// catalogApp answers searches and playlists without a session.
	catalogApp = application{sabr.Client{
		Name: 1, Version: "2.20261222.00.00", OSName: "Windows", OSVersion: "10.0",
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36",
	}, "WEB", "DESKTOP", ""}
)

// API sends requests to YouTube.
type API struct {
	http     *http.Client
	ipv4     *http.Client
	language string
	region   string
	account  *Account
	solver   *playerjs.Solver

	mutex   sync.Mutex
	visitor string
}

// New returns an API with optional account cookies. The cache directory keeps extracted player scripts.
func New(language, region, cache string, account *Account) *API {
	client := newClient(dialIPv6)
	return &API{
		http: client, ipv4: newClient(dialIPv4), language: language, region: region, account: account, solver: playerjs.NewSolver(client, cache),
	}
}

// newClient returns an HTTP client that opens connections with a dial function.
func newClient(dial func(ctx context.Context, network, address string) (net.Conn, error)) *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, DialContext: dial, ForceAttemptHTTP2: true, MaxIdleConnsPerHost: 16, IdleConnTimeout: 90 * time.Second,
	}}
}

// dialIPv4 opens a connection over IPv4.
func dialIPv4(ctx context.Context, _, address string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp4", address)
}

// HasIPv6 reports whether requests have a second address family.
func HasIPv6() bool { return hasIPv6() }

// HasAccount reports whether account cookies are available.
func (a *API) HasAccount() bool { return a.account != nil }

// dialIPv6 tries the IPv6 addresses of a host in sequence, 250 ms each, or the default dial when it has none.
// YouTube limits anonymous requests by address, and shared IPv4 addresses reach the limit first.
func dialIPv6(ctx context.Context, network, address string) (net.Conn, error) {
	var dialer net.Dialer
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip6", host)
	if err != nil || !hasIPv6() {
		return dialer.DialContext(ctx, network, address)
	}
	for _, ip := range addresses {
		dialer.Timeout = 250 * time.Millisecond
		if connection, err := dialer.DialContext(ctx, "tcp6", net.JoinHostPort(ip.String(), port)); err == nil {
			return connection, nil
		}
	}
	dialer.Timeout = 10 * time.Second
	return dialer.DialContext(ctx, network, address)
}

// hasIPv6 reports whether the system has a route to a public IPv6 address. It sends no packet.
var hasIPv6 = sync.OnceValue(func() bool {
	connection, err := net.Dial("udp6", "[2001:4860:4860::8888]:53")
	if err != nil {
		return false
	}
	connection.Close()
	return true
})

// post sends an InnerTube request and decodes the JSON response.
func (a *API) post(ctx context.Context, app application, access Access, endpoint string, body map[string]any, result any) error {
	client := map[string]any{
		"hl": cmp.Or(app.language, a.language), "gl": a.region, "clientName": app.name, "clientVersion": app.Version, "platform": app.platform,
		"osName": app.OSName, "osVersion": app.OSVersion, "userAgent": app.UserAgent,
	}
	if app.DeviceMake != "" {
		client["deviceMake"], client["deviceModel"] = app.DeviceMake, app.DeviceModel
	}
	if access.Visitor != "" {
		client["visitorData"] = access.Visitor
	}
	body["context"] = map[string]any{"client": client}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/youtubei/v1/"+endpoint+"?prettyPrint=false", bytes.NewReader(data))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", origin)
	request.Header.Set("X-Youtube-Client-Name", strconv.Itoa(app.Name))
	request.Header.Set("X-Youtube-Client-Version", app.Version)
	if access.Visitor != "" {
		request.Header.Set("X-Goog-Visitor-Id", access.Visitor)
	}
	content, err := a.send(request, app.UserAgent, access)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(content, result); err != nil {
		return errors.New(errors.ResponseInvalid, "%s: %v", endpoint, err)
	}
	return nil
}

// get returns the content of an address of www.youtube.com.
func (a *API) get(ctx context.Context, address, userAgent string, access Access) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New(errors.ResponseInvalid, "%v", err)
	}
	return a.send(request, userAgent, access)
}

// send runs a request and returns the body of a successful response. Cookies are only sent to www.youtube.com.
func (a *API) send(request *http.Request, userAgent string, access Access) ([]byte, error) {
	request.Header.Set("User-Agent", userAgent)
	if access.Account {
		if request.URL.Scheme+"://"+request.URL.Host != origin {
			return nil, errors.New(errors.ResponseInvalid, "account request to unexpected host %s", request.URL.Host)
		}
		a.account.sign(request, time.Now())
	}
	client := a.http
	if access.IPv4 {
		client = a.ipv4
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.Network(request.Context(), err)
	}
	defer response.Body.Close()
	name := strings.TrimPrefix(request.URL.Path, "/youtubei/v1/")
	switch {
	case response.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New(errors.RateLimited, "%s returned status 429", name)
	case access.Account && (response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden):
		return nil, errors.New(errors.AccountRejected, "%s returned status %d", name, response.StatusCode)
	case response.StatusCode != http.StatusOK:
		return nil, errors.New(errors.RequestFailed, "%s returned status %d", name, response.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, maxResponse))
	if err != nil {
		return nil, errors.Network(request.Context(), err)
	}
	return content, nil
}
