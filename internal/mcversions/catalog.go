// Package mcversions switches a Minecraft server to another game version
// or loader (Vanilla, Paper, Purpur, Fabric, Forge, NeoForge) without a
// reinstall. Versions and install steps come from the MCJars catalog
// (https://mcjars.app), the same source other Pterodactyl version changers
// use; the files are fetched by Wings straight into the server's folder,
// optionally after a backup. Switches are recorded in
// phoenix_version_changes.
package mcversions

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/api"
)

// DefaultCatalogURL is the public MCJars versions API.
const DefaultCatalogURL = "https://versions.mcjars.app"

// Loader is a server software a server can switch to.
type Loader struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Modded loaders load mods instead of plugins.
	Modded bool `json:"modded"`
}

// Loaders are the server types offered, in the order they are shown.
var Loaders = []Loader{
	{ID: "VANILLA", Name: "Vanilla"},
	{ID: "PAPER", Name: "Paper"},
	{ID: "PURPUR", Name: "Purpur"},
	{ID: "FABRIC", Name: "Fabric", Modded: true},
	{ID: "FORGE", Name: "Forge", Modded: true},
	{ID: "NEOFORGE", Name: "NeoForge", Modded: true},
}

// LoaderByID returns the loader with that id, ignoring case.
func LoaderByID(id string) (Loader, bool) {
	for _, l := range Loaders {
		if strings.EqualFold(l.ID, id) {
			return l, true
		}
	}
	return Loader{}, false
}

// Step is one install action of a build.
type Step struct {
	// Type is "download", "unzip" or "remove".
	Type     string `json:"type"`
	URL      string `json:"url,omitempty"`
	File     string `json:"file,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Location string `json:"location,omitempty"`
}

// Build is one downloadable build of a version.
type Build struct {
	ID           uint64 `json:"id"`
	Name         string `json:"name"`
	BuildNumber  int64  `json:"buildNumber"`
	Experimental bool   `json:"experimental"`
	VersionID    string `json:"versionId"`
	Created      string `json:"created"`
	// Installation is a list of groups of steps, run in order.
	Installation [][]Step `json:"installation"`
}

// Version is a Minecraft version with its newest build.
type Version struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Supported bool   `json:"supported"`
	Java      int    `json:"java"`
	Builds    int    `json:"builds"`
	Created   string `json:"created"`
	Latest    Build  `json:"latest"`
}

// Catalog reads versions and builds from an MCJars-compatible API and
// caches the answers for a while.
type Catalog struct {
	// BaseURL returns the API's base URL; empty means DefaultCatalogURL.
	BaseURL func(ctx context.Context) string
	HTTP    *http.Client
	TTL     time.Duration

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	at   time.Time
	body []byte
}

func (c *Catalog) base(ctx context.Context) string {
	b := ""
	if c.BaseURL != nil {
		b = strings.TrimSpace(c.BaseURL(ctx))
	}
	if b == "" {
		b = DefaultCatalogURL
	}
	return strings.TrimRight(b, "/")
}

func (c *Catalog) ttl() time.Duration {
	if c.TTL > 0 {
		return c.TTL
	}
	return 30 * time.Minute
}

func unavailable() error {
	return api.NewError(http.StatusBadGateway, "DisplayException", "The Minecraft version list could not be loaded. Please try again in a moment.")
}

func (c *Catalog) get(ctx context.Context, path string) ([]byte, error) {
	u := c.base(ctx) + path
	c.mu.Lock()
	if e, ok := c.cache[u]; ok && time.Since(e.at) < c.ttl() {
		c.mu.Unlock()
		return e.body, nil
	}
	c.mu.Unlock()

	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Phoenix Panel (version switcher)")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, unavailable()
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			return nil, api.ErrNotFound
		}
		return nil, unavailable()
	}
	c.mu.Lock()
	if c.cache == nil {
		c.cache = map[string]cached{}
	}
	c.cache[u] = cached{at: time.Now(), body: body}
	c.mu.Unlock()
	return body, nil
}

// Versions lists a loader's Minecraft versions, newest first.
func (c *Catalog) Versions(ctx context.Context, loader string) ([]Version, error) {
	body, err := c.get(ctx, "/api/v2/builds/"+url.PathEscape(loader))
	if err != nil {
		return nil, err
	}
	// "builds" is an object keyed by version, oldest first; the key order
	// is kept by decoding it as a token stream.
	var raw struct {
		Success bool            `json:"success"`
		Builds  json.RawMessage `json:"builds"`
	}
	if err := json.Unmarshal(body, &raw); err != nil || !raw.Success {
		return nil, unavailable()
	}
	dec := json.NewDecoder(strings.NewReader(string(raw.Builds)))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, unavailable()
	}
	var out []Version
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, unavailable()
		}
		var v Version
		if err := dec.Decode(&v); err != nil {
			return nil, unavailable()
		}
		v.ID = fmt.Sprint(t)
		out = append(out, v)
	}
	// Newest first.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// Builds lists the builds of one version, newest first.
func (c *Catalog) Builds(ctx context.Context, loader, version string) ([]Build, error) {
	body, err := c.get(ctx, "/api/v2/builds/"+url.PathEscape(loader)+"/"+url.PathEscape(version))
	if err != nil {
		return nil, err
	}
	var raw struct {
		Success bool    `json:"success"`
		Builds  []Build `json:"builds"`
	}
	if err := json.Unmarshal(body, &raw); err != nil || !raw.Success {
		return nil, unavailable()
	}
	return raw.Builds, nil
}

// Version returns one version of a loader, or api.ErrNotFound.
func (c *Catalog) Version(ctx context.Context, loader, version string) (*Version, error) {
	list, err := c.Versions(ctx, loader)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == version {
			return &list[i], nil
		}
	}
	return nil, api.ErrNotFound
}
