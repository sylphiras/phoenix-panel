package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/version"
)

// ReleasesURL is where the latest release is looked up (like Pterodactyl's
// SoftwareVersionService, which reads cdn.pterodactyl.io). Only a plain GET
// is sent; set PHOENIX_UPDATE_CHECK=false to turn the check off.
var ReleasesURL = "https://api.github.com/repos/sylphiras/phoenix-panel/releases/latest"

var latestCache struct {
	sync.Mutex
	tag, url string
	at       time.Time
}

func latestRelease(ctx context.Context) (tag, url string) {
	latestCache.Lock()
	defer latestCache.Unlock()
	// Cached for an hour, and for 10 minutes after a failure.
	if !latestCache.at.IsZero() && (time.Since(latestCache.at) < time.Hour && latestCache.tag != "" || time.Since(latestCache.at) < 10*time.Minute) {
		return latestCache.tag, latestCache.url
	}
	latestCache.at = time.Now()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	u := ReleasesURL
	if v := os.Getenv("PHOENIX_RELEASES_URL"); v != "" {
		u = v
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "phoenix-panel")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", ""
	}
	var body struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if json.NewDecoder(res.Body).Decode(&body) != nil {
		return "", ""
	}
	latestCache.tag, latestCache.url = body.TagName, body.HTMLURL
	return body.TagName, body.HTMLURL
}

var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

// newer reports whether release b is newer than a. Development builds
// (no version number) are never reported as outdated.
func newer(a, b string) bool {
	ma, mb := semverRe.FindStringSubmatch(a), semverRe.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(ma[i])
		y, _ := strconv.Atoi(mb[i])
		if x != y {
			return y > x
		}
	}
	return false
}

// versionInfo is the admin overview's "new version available" check
// (SoftwareVersionService::isLatestPanel).
func (h *Handler) versionInfo(w http.ResponseWriter, r *http.Request) error {
	out := map[string]any{"current": version.Version, "latest": nil, "update_available": false, "url": nil}
	if os.Getenv("PHOENIX_UPDATE_CHECK") != "false" {
		if tag, url := latestRelease(r.Context()); tag != "" {
			out["latest"], out["url"], out["update_available"] = tag, url, newer(version.Version, tag)
		}
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
	return nil
}
