package youtube

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"maps"
	"os"
	"strings"

	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/sabr"
)

// Application is a YouTube client and the identity it sends.
type Application struct {
	sabr.Client
	Name     string `json:"name"`
	Platform string `json:"platform"`
	// PlayerScript is set for clients whose streaming addresses need the player script.
	PlayerScript bool `json:"player_script"`
	// Context has additional fields of the client in every request.
	Context map[string]any `json:"context"`
	// language replaces the configured language when it is set.
	language string
}

// Clients selects the application of each kind of request: videos without an account, videos with it, and searches, playlists and numbers.
type Clients struct {
	Anonymous Application `json:"anonymous"`
	Account   Application `json:"account"`
	Catalog   Application `json:"catalog"`
}

//go:embed clients.json
var builtinClients []byte

// LoadClients returns the clients of the program with the changes of an optional file. A missing field keeps its value.
func LoadClients(path string) (*Clients, error) {
	clients := &Clients{}
	sources := [][]byte{builtinClients}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, errors.New(errors.InvalidConfig, "clients file: %v", err)
		}
		sources = append(sources, data)
	}
	for _, data := range sources {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(clients); err != nil {
			return nil, errors.New(errors.InvalidConfig, "clients file: %s", strings.TrimPrefix(err.Error(), "json: "))
		}
	}
	for role, app := range clients.roles() {
		if app.Name == "" || app.ID < 1 || app.Version == "" || app.UserAgent == "" {
			return nil, errors.New(errors.InvalidConfig, "clients file: %s has an empty name, id, version or user_agent", role)
		}
	}
	return clients, nil
}

// roles returns the applications by their name in the file.
func (c *Clients) roles() map[string]Application {
	return map[string]Application{"anonymous": c.Anonymous, "account": c.Account, "catalog": c.Catalog}
}

// Versions describes the application of each role, such as VISIONOS 1.02.
func (c *Clients) Versions() map[string]string {
	versions := map[string]string{}
	for role, app := range c.roles() {
		versions[role] = app.Name + " " + app.Version
	}
	return versions
}

// context returns the client part of a request.
func (a Application) context(language, region, visitor string) map[string]any {
	client := map[string]any{"clientName": a.Name, "clientVersion": a.Version, "hl": language, "gl": region}
	for name, value := range map[string]string{
		"platform": a.Platform, "osName": a.OSName, "osVersion": a.OSVersion, "deviceMake": a.DeviceMake, "deviceModel": a.DeviceModel,
		"userAgent": a.UserAgent, "visitorData": visitor,
	} {
		if value != "" {
			client[name] = value
		}
	}
	maps.Copy(client, a.Context)
	return client
}
