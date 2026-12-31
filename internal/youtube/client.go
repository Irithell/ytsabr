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

	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/playerjs"
)

// maxResponse limits the size of one JSON response.
const maxResponse = 64 << 20

// API sends requests to YouTube.
type API struct {
	http     *http.Client
	ipv4     *http.Client
	language string
	region   string
	clients  *Clients
	account  *Account
	solver   *playerjs.Solver

	mutex   sync.Mutex
	visitor string
}

// New returns an API with optional account cookies. The cache directory keeps extracted player scripts.
func New(clients *Clients, language, region, cache string, account *Account) *API {
	client := newClient(dialIPv6)
	return &API{
		http: client, ipv4: newClient(dialIPv4), language: language, region: region, clients: clients, account: account, solver: playerjs.NewSolver(client, cache),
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

// Clients describes the YouTube client of each kind of request.
func (a *API) Clients() map[string]string { return a.clients.Versions() }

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
func (a *API) post(ctx context.Context, app Application, access Access, endpoint string, body map[string]any, result any) error {
	body["context"] = map[string]any{"client": app.context(cmp.Or(app.language, a.language), a.region, access.Visitor)}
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
	request.Header.Set("X-Youtube-Client-Name", strconv.Itoa(app.ID))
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
