package playerjs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"github.com/Irithell/ytsabr/internal/errors"
)

const (
	// refresh is the time between checks for a new player.
	refresh = 6 * time.Hour
	// runLimit stops a script that does not finish.
	runLimit = 10 * time.Second
	// solve calls the player function and returns the rewritten `n` parameter.
	solve = `(function(value){
var address=solver("https://solver.googlevideo.com/videoplayback?expire=1&n="+encodeURIComponent(value),"","");
Object.getOwnPropertyNames(Object.getPrototypeOf(address)).forEach(function(name){
if(["constructor","clone","set","get"].indexOf(name)<0&&typeof address[name]==="function")address[name]()});
return address.get("n")})`
)

var identifierPattern = regexp.MustCompile(`player\\?/([0-9a-zA-Z_-]{8,})\\?/`)

// Solver rewrites streaming addresses with the current player of YouTube.
type Solver struct {
	client  *http.Client
	cache   string
	mutex   sync.Mutex
	current *player
	checked time.Time
}

// player is a loaded script. The JavaScript engine runs one call at a time.
type player struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Script    string `json:"script"`
	engine    *goja.Runtime
	function  goja.Callable
}

// NewSolver returns a solver that saves extracted scripts in a directory.
func NewSolver(client *http.Client, cache string) *Solver {
	return &Solver{client: client, cache: cache}
}

// Timestamp returns the signature timestamp that identifies the player in requests.
func (s *Solver) Timestamp(ctx context.Context) (string, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if err := s.load(ctx); err != nil {
		return "", err
	}
	return s.current.Timestamp, nil
}

// Rewrite replaces the `n` parameter of a streaming address. Without it the media server refuses the address.
func (s *Solver) Rewrite(ctx context.Context, address string) (string, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return "", errors.New(errors.ResponseInvalid, "streaming address: %v", err)
	}
	query := parsed.Query()
	value := query.Get("n")
	if value == "" {
		return address, nil
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if err := s.load(ctx); err != nil {
		return "", err
	}
	solved, err := s.current.solve(value)
	if err != nil {
		return "", err
	}
	query.Set("n", solved)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

// load prepares the current player. A failed check keeps a player that is already loaded.
func (s *Solver) load(ctx context.Context) error {
	if s.current != nil && time.Since(s.checked) < refresh {
		return nil
	}
	page, err := s.fetch(ctx, "/iframe_api")
	if err == nil {
		match := identifierPattern.FindStringSubmatch(page)
		switch {
		case match == nil:
			err = errors.New(errors.PlayerScript, "player identifier not found")
		case s.current == nil || s.current.ID != match[1]:
			var next *player
			if next, err = s.open(ctx, match[1]); err == nil {
				s.current = next
			}
		}
	}
	if err != nil && s.current == nil {
		return err
	}
	s.checked = time.Now()
	return nil
}

// open loads a player from the cache or from YouTube.
func (s *Solver) open(ctx context.Context, id string) (*player, error) {
	path := filepath.Join(s.cache, "player-"+id+".json")
	if data, err := os.ReadFile(path); err == nil {
		var saved player
		if json.Unmarshal(data, &saved) == nil && saved.start() == nil {
			return &saved, nil
		}
	}
	source, err := s.fetch(ctx, "/s/player/"+id+"/player_es6.vflset/en_US/base.js")
	if err != nil {
		return nil, err
	}
	next := &player{ID: id}
	if next.Script, next.Timestamp, err = Extract(source); err != nil {
		return nil, errors.New(errors.PlayerScript, "player %s: %v", id, err)
	}
	if err := next.start(); err != nil {
		return nil, err
	}
	data, err := json.Marshal(next)
	temporary := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err == nil {
		err = os.WriteFile(temporary, data, 0o600)
	}
	if err == nil {
		err = os.Rename(temporary, path)
	}
	if err != nil {
		return nil, errors.New(errors.FileIO, "player cache: %v", err)
	}
	return next, nil
}

// start runs the script and checks that it changes a value.
func (p *player) start() error {
	p.engine = goja.New()
	timer := time.AfterFunc(runLimit, func() { p.engine.Interrupt("time limit") })
	defer timer.Stop()
	if _, err := p.engine.RunString(p.Script); err != nil {
		return errors.New(errors.PlayerScript, "player %s: %v", p.ID, err)
	}
	value, err := p.engine.RunString(solve)
	if err != nil {
		return errors.New(errors.PlayerScript, "player %s: %v", p.ID, err)
	}
	p.function, _ = goja.AssertFunction(value)
	_, err = p.solve("abcdefghijklmnop")
	return err
}

// solve computes one `n` parameter.
func (p *player) solve(value string) (string, error) {
	timer := time.AfterFunc(runLimit, func() { p.engine.Interrupt("time limit") })
	defer func() {
		timer.Stop()
		p.engine.ClearInterrupt()
	}()
	result, err := p.function(goja.Undefined(), p.engine.ToValue(value))
	if err != nil {
		return "", errors.New(errors.PlayerScript, "player %s: %v", p.ID, err)
	}
	solved, ok := result.Export().(string)
	if !ok || solved == "" || solved == value || strings.HasPrefix(solved, "enhanced_except_") {
		return "", errors.New(errors.PlayerScript, "player %s returned no parameter", p.ID)
	}
	return solved, nil
}

// fetch returns a text resource of www.youtube.com.
func (s *Solver) fetch(ctx context.Context, path string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.youtube.com"+path, nil)
	if err != nil {
		return "", err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return "", errors.Network(ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", errors.New(errors.RequestFailed, "player returned status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err != nil {
		return "", errors.Network(ctx, err)
	}
	return string(data), nil
}
