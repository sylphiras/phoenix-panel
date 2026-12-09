package client

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/sylphiras/phoenix-panel/internal/alerts"
	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/stats"
)

// Resource graphs and alert webhooks are Phoenix features: these routes are
// new and change no Pterodactyl response.

// serverStats returns a server's resource history for the graphs:
// GET /servers/{server}/stats?range=1h (1h, 6h, 24h, 7d or 30d).
func (h *Handler) serverStats(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	name := r.URL.Query().Get("range")
	if name == "" {
		name = "1h"
	}
	span, ok := stats.RangeDuration(name)
	if !ok {
		return api.BadRequest("The range must be one of 1h, 6h, 24h, 7d or 30d.")
	}
	retention := stats.Retention(ctx, h.Settings)
	ranges := []string{}
	for _, x := range stats.Ranges {
		if x.Duration <= retention || x.Name == "1h" {
			ranges = append(ranges, x.Name)
		}
	}
	s := srv(r).Server
	until := time.Now().UTC()
	points := []stats.Point{}
	var step time.Duration
	enabled := h.Settings.Bool(ctx, stats.KeyEnabled)
	if enabled {
		var err error
		if points, step, err = stats.History(ctx, h.DB, s.ID, until.Add(-span), until, stats.MaxPoints); err != nil {
			return err
		}
	}
	const mib = 1024 * 1024
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"enabled":          enabled,
		"range":            name,
		"ranges":           ranges,
		"from":             until.Add(-span),
		"to":               until,
		"interval_seconds": int64(stats.Interval(ctx, h.Settings) / time.Second),
		"step_seconds":     int64(step / time.Second),
		"retention_days":   int64(retention / (24 * time.Hour)),
		"limits":           map[string]any{"cpu": s.CPU, "memory_bytes": int64(s.Memory) * mib, "disk_bytes": int64(s.Disk) * mib},
		"points":           points,
	}})
	return nil
}

// alertScope allows the server owner and root admins to manage a server's
// webhooks, while the admin lets owners add them.
func (h *Handler) alertScope(r *http.Request) (*uint32, error) {
	sc, u := srv(r), user(r)
	if !u.RootAdmin && sc.Server.OwnerID != u.ID {
		return nil, api.Forbidden("Only the owner of this server can manage its alerts.")
	}
	d := alerts.ReadDefaults(r.Context(), h.Settings)
	if !u.RootAdmin && (!d.Enabled || !d.ServerWebhooks) {
		return nil, api.Forbidden("Alerts for servers are turned off on this panel.")
	}
	id := sc.Server.ID
	return &id, nil
}

func (h *Handler) alertRoutes(r chi.Router) {
	if h.Alerts == nil {
		return
	}
	r.Route("/alerts/webhooks", func(r chi.Router) { h.Alerts.Routes(r, h.alertScope) })
}
