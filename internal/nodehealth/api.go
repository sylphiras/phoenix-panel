package nodehealth

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
)

// NodeHealth is one node in GET /api/phoenix/nodes/health.
type NodeHealth struct {
	ID          uint32     `json:"id"`
	Name        string     `json:"name"`
	Location    string     `json:"location"`
	Maintenance bool       `json:"maintenance"`
	Online      *bool      `json:"online"`
	CheckedAt   *time.Time `json:"checked_at"`
	Uptime24h   *float64   `json:"uptime_24h"`

	// The rest is only shown to admins.
	FQDN         string     `json:"fqdn,omitempty"`
	OnlineSince  *time.Time `json:"online_since,omitempty"`
	LastOnlineAt *time.Time `json:"last_online_at,omitempty"`
	LatencyMS    *int64     `json:"latency_ms,omitempty"`
	Version      *string    `json:"version,omitempty"`
	Error        *string    `json:"error,omitempty"`
	Uptime7d     *float64   `json:"uptime_7d,omitempty"`
	Stats        *Stats     `json:"stats,omitempty"`
	Allocated    *Allocated `json:"allocated,omitempty"`
}

// Allocated is what the panel has assigned to the node's servers, against
// the node's limits (MB).
type Allocated struct {
	Servers            int   `json:"servers"`
	Memory             int64 `json:"memory"`
	Disk               int64 `json:"disk"`
	MemoryLimit        int64 `json:"memory_limit"`
	DiskLimit          int64 `json:"disk_limit"`
	MemoryOverallocate int64 `json:"memory_overallocate"`
	DiskOverallocate   int64 `json:"disk_overallocate"`
}

type row struct {
	ID           uint32     `db:"id"`
	Name         string     `db:"name"`
	FQDN         string     `db:"fqdn"`
	Location     string     `db:"location"`
	Maintenance  bool       `db:"maintenance_mode"`
	Memory       int64      `db:"memory"`
	MemoryOver   int64      `db:"memory_overallocate"`
	Disk         int64      `db:"disk"`
	DiskOver     int64      `db:"disk_overallocate"`
	Online       *bool      `db:"online"`
	CheckedAt    *time.Time `db:"checked_at"`
	OnlineSince  *time.Time `db:"online_since"`
	LastOnlineAt *time.Time `db:"last_online_at"`
	LatencyMS    *int64     `db:"latency_ms"`
	Version      *string    `db:"version"`
	Stats        *string    `db:"stats"`
	Error        *string    `db:"error"`
}

// Routes registers GET /. The caller authenticates the request.
func (m *Monitor) Routes(r chi.Router) {
	w := func(f api.HandlerFunc) http.HandlerFunc { return api.Wrap(m.Log, f) }
	r.Get("/", w(m.list))
}

// AdminRoutes registers POST /refresh for admins.
func (m *Monitor) AdminRoutes(r chi.Router) {
	w := func(f api.HandlerFunc) http.HandlerFunc { return api.Wrap(m.Log, f) }
	r.Post("/refresh", w(func(w http.ResponseWriter, r *http.Request) error {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
		defer cancel()
		m.CheckAll(ctx)
		return m.list(w, r)
	}))
}

func (m *Monitor) list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u := auth.FromContext(ctx).User
	admin := u.RootAdmin
	enabled := m.Settings.Bool(ctx, KeyEnabled)
	public := m.Settings.Bool(ctx, KeyPublic)
	out := []NodeHealth{}
	if !enabled || (!admin && !public) {
		api.WriteJSON(w, http.StatusOK, map[string]any{"data": out, "meta": map[string]any{"enabled": enabled, "detailed": admin}})
		return nil
	}
	q := `SELECT nodes.id, nodes.name, nodes.fqdn, locations.short AS location, nodes.maintenance_mode, nodes.memory, nodes.memory_overallocate,
		nodes.disk, nodes.disk_overallocate, s.online, s.checked_at, s.online_since, s.last_online_at, s.latency_ms, s.version, s.stats, s.error
		FROM nodes JOIN locations ON locations.id = nodes.location_id
		LEFT JOIN phoenix_node_status s ON s.node_id = nodes.id`
	args := []any{}
	if !admin {
		q += ` WHERE nodes.id IN (SELECT servers.node_id FROM servers LEFT JOIN subusers ON subusers.server_id = servers.id
			WHERE servers.owner_id = ? OR subusers.user_id = ?)`
		args = append(args, u.ID, u.ID)
	}
	q += " ORDER BY nodes.name"
	var rows []row
	if err := m.DB.SelectContext(ctx, &rows, q, args...); err != nil {
		return err
	}
	now := m.now()
	uptime := func(since time.Duration) (map[uint32]float64, error) {
		var res []struct {
			NodeID uint32  `db:"node_id"`
			Up     float64 `db:"up"`
		}
		err := m.DB.SelectContext(ctx, &res, "SELECT node_id, AVG(online) * 100 AS up FROM phoenix_node_checks WHERE checked_at >= ? GROUP BY node_id", now.Add(-since))
		out := map[uint32]float64{}
		for _, x := range res {
			out[x.NodeID] = x.Up
		}
		return out, err
	}
	day, err := uptime(24 * time.Hour)
	if err != nil {
		return err
	}
	var week map[uint32]float64
	alloc := map[uint32]*Allocated{}
	if admin {
		if week, err = uptime(History); err != nil {
			return err
		}
		var sums []struct {
			NodeID  uint32 `db:"node_id"`
			Servers int    `db:"servers"`
			Memory  int64  `db:"memory"`
			Disk    int64  `db:"disk"`
		}
		if err := m.DB.SelectContext(ctx, &sums, "SELECT node_id, COUNT(*) AS servers, COALESCE(SUM(memory), 0) AS memory, COALESCE(SUM(disk), 0) AS disk FROM servers GROUP BY node_id"); err != nil {
			return err
		}
		for _, s := range sums {
			alloc[s.NodeID] = &Allocated{Servers: s.Servers, Memory: s.Memory, Disk: s.Disk}
		}
	}
	for _, x := range rows {
		h := NodeHealth{ID: x.ID, Name: x.Name, Location: x.Location, Maintenance: x.Maintenance, Online: x.Online, CheckedAt: x.CheckedAt}
		if v, ok := day[x.ID]; ok {
			h.Uptime24h = &v
		}
		if admin {
			h.FQDN, h.OnlineSince, h.LastOnlineAt, h.LatencyMS, h.Version, h.Error = x.FQDN, x.OnlineSince, x.LastOnlineAt, x.LatencyMS, x.Version, x.Error
			if v, ok := week[x.ID]; ok {
				h.Uptime7d = &v
			}
			if x.Stats != nil {
				var s Stats
				if json.Unmarshal([]byte(*x.Stats), &s) == nil {
					h.Stats = &s
				}
			}
			a := alloc[x.ID]
			if a == nil {
				a = &Allocated{}
			}
			a.MemoryLimit, a.DiskLimit, a.MemoryOverallocate, a.DiskOverallocate = x.Memory, x.Disk, x.MemoryOver, x.DiskOver
			h.Allocated = a
		}
		out = append(out, h)
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": out, "meta": map[string]any{"enabled": enabled, "detailed": admin}})
	return nil
}
