// Package stats samples every server's resource use from Wings on an
// interval and keeps the history in phoenix_server_stats, for the server
// graphs. Samples are pruned after the configured retention.
package stats

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/settings"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

// Setting keys.
const (
	KeyEnabled   = "phoenix:stats:enabled"
	KeyInterval  = "phoenix:stats:interval"
	KeyRetention = "phoenix:stats:retention_days"
)

// MinInterval is the shortest sampling interval.
const MinInterval = 15 * time.Second

func init() {
	settings.RegisterDefaults(map[string]string{
		KeyEnabled:   "true",
		KeyInterval:  "60",
		KeyRetention: "7",
	})
}

// Sample is one server's resource use at one moment.
type Sample struct {
	ServerID         uint32    `db:"server_id"`
	At               time.Time `db:"recorded_at"`
	State            string    `db:"state"`
	CPU              float64   `db:"cpu"`
	MemoryBytes      int64     `db:"memory_bytes"`
	MemoryLimitBytes int64     `db:"memory_limit_bytes"`
	DiskBytes        int64     `db:"disk_bytes"`
	RxBytes          int64     `db:"rx_bytes"`
	TxBytes          int64     `db:"tx_bytes"`
	UptimeMS         int64     `db:"uptime_ms"`
}

// Running reports whether the server's process is up.
func (s Sample) Running() bool { return Up(s.State) }

// Up reports whether a Wings power state means the process is up.
func Up(state string) bool {
	return strings.EqualFold(state, "running") || strings.EqualFold(state, "starting")
}

// Collector takes the samples.
type Collector struct {
	DB       *sqlx.DB
	Wings    *wings.Client
	Settings *settings.Store
	Log      *slog.Logger
	Now      func() time.Time
	// OnSamples, when set, is called with each node's samples after they
	// are saved (alerts use it).
	OnSamples func(ctx context.Context, node *models.Node, samples []Sample)

	mu sync.Mutex
}

func (c *Collector) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Interval is the configured sampling interval.
func Interval(ctx context.Context, st *settings.Store) time.Duration {
	d := time.Duration(st.Int(ctx, KeyInterval, 60)) * time.Second
	if d < MinInterval {
		d = MinInterval
	}
	return d
}

// Retention is how long samples are kept.
func Retention(ctx context.Context, st *settings.Store) time.Duration {
	days := st.Int(ctx, KeyRetention, 7)
	if days < 1 {
		days = 1
	}
	if days > 90 {
		days = 90
	}
	return time.Duration(days) * 24 * time.Hour
}

// Loop samples all nodes on the configured interval until ctx ends.
func (c *Collector) Loop(ctx context.Context) {
	lastPrune := time.Time{}
	for {
		if c.Settings.Bool(ctx, KeyEnabled) {
			c.CollectAll(ctx)
			if time.Since(lastPrune) > time.Hour {
				if err := c.Prune(ctx); err != nil && ctx.Err() == nil {
					c.Log.Warn("pruning server stats failed", "error", err)
				}
				lastPrune = time.Now()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(Interval(ctx, c.Settings)):
		}
	}
}

// Prune deletes samples older than the retention, in batches.
func (c *Collector) Prune(ctx context.Context) error {
	cutoff := c.now().Add(-Retention(ctx, c.Settings))
	for {
		res, err := c.DB.ExecContext(ctx, "DELETE FROM phoenix_server_stats WHERE recorded_at < ? LIMIT 5000", cutoff)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n < 5000 {
			return nil
		}
	}
}

// CollectAll samples every node in parallel.
func (c *Collector) CollectAll(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var nodes []models.Node
	if err := c.DB.SelectContext(ctx, &nodes, "SELECT * FROM nodes"); err != nil {
		if ctx.Err() == nil {
			c.Log.Warn("listing nodes for server stats failed", "error", err)
		}
		return
	}
	var wg sync.WaitGroup
	for i := range nodes {
		wg.Add(1)
		go func(n *models.Node) {
			defer wg.Done()
			if err := c.Collect(ctx, n); err != nil && ctx.Err() == nil {
				c.Log.Debug("collecting server stats failed", "node", n.ID, "error", err)
			}
		}(&nodes[i])
	}
	wg.Wait()
}

// Collect samples the servers of one node and saves them. A node that does
// not answer leaves a gap in its servers' graphs.
func (c *Collector) Collect(ctx context.Context, n *models.Node) error {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, body, err := c.Wings.Do(cctx, n, wings.Request{Method: http.MethodGet, Path: "/api/servers"})
	if err != nil {
		return err
	}
	var ids []struct {
		ID   uint32 `db:"id"`
		UUID string `db:"uuid"`
	}
	if err := c.DB.SelectContext(ctx, &ids, "SELECT id, uuid FROM servers WHERE node_id = ?", n.ID); err != nil {
		return err
	}
	byUUID := make(map[string]uint32, len(ids))
	for _, x := range ids {
		byUUID[x.UUID] = x.ID
	}
	samples := Parse(body, byUUID, c.now())
	if len(samples) == 0 {
		return nil
	}
	if _, err := c.DB.NamedExecContext(ctx, `INSERT INTO phoenix_server_stats
		(server_id, recorded_at, state, cpu, memory_bytes, memory_limit_bytes, disk_bytes, rx_bytes, tx_bytes, uptime_ms)
		VALUES (:server_id, :recorded_at, :state, :cpu, :memory_bytes, :memory_limit_bytes, :disk_bytes, :rx_bytes, :tx_bytes, :uptime_ms)`, samples); err != nil {
		return err
	}
	if c.OnSamples != nil {
		c.OnSamples(ctx, n, samples)
	}
	return nil
}

// Parse reads Wings' GET /api/servers and keeps the servers the panel
// knows (byUUID maps a server's UUID to its ID).
func Parse(body []byte, byUUID map[string]uint32, at time.Time) []Sample {
	var list []struct {
		State         string `json:"state"`
		Configuration struct {
			UUID string `json:"uuid"`
		} `json:"configuration"`
		Utilization struct {
			MemoryBytes      int64   `json:"memory_bytes"`
			MemoryLimitBytes int64   `json:"memory_limit_bytes"`
			CPUAbsolute      float64 `json:"cpu_absolute"`
			DiskBytes        int64   `json:"disk_bytes"`
			Uptime           int64   `json:"uptime"`
			State            string  `json:"state"`
			Network          struct {
				Rx int64 `json:"rx_bytes"`
				Tx int64 `json:"tx_bytes"`
			} `json:"network"`
		} `json:"utilization"`
	}
	if json.Unmarshal(body, &list) != nil {
		return nil
	}
	out := make([]Sample, 0, len(list))
	for _, s := range list {
		id, ok := byUUID[s.Configuration.UUID]
		if !ok {
			continue
		}
		u := s.Utilization
		state := s.State
		if state == "" {
			state = u.State
		}
		if state == "" {
			state = "offline"
		}
		if len(state) > 16 {
			state = state[:16]
		}
		cpu := u.CPUAbsolute
		if cpu < 0 {
			cpu = 0
		}
		if cpu > 999999 {
			cpu = 999999
		}
		out = append(out, Sample{
			ServerID: id, At: at.UTC().Truncate(time.Second), State: strings.ToLower(state), CPU: cpu,
			MemoryBytes: nonNeg(u.MemoryBytes), MemoryLimitBytes: nonNeg(u.MemoryLimitBytes), DiskBytes: nonNeg(u.DiskBytes),
			RxBytes: nonNeg(u.Network.Rx), TxBytes: nonNeg(u.Network.Tx), UptimeMS: nonNeg(u.Uptime),
		})
	}
	return out
}

func nonNeg(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}
