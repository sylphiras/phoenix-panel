package stats

import (
	"context"
	"math"
	"time"

	"github.com/jmoiron/sqlx"
)

// Ranges are the history spans the graphs offer.
var Ranges = []struct {
	Name     string
	Duration time.Duration
}{
	{"1h", time.Hour},
	{"6h", 6 * time.Hour},
	{"24h", 24 * time.Hour},
	{"7d", 7 * 24 * time.Hour},
	{"30d", 30 * 24 * time.Hour},
}

// RangeDuration returns the span of a named range, or false.
func RangeDuration(name string) (time.Duration, bool) {
	for _, r := range Ranges {
		if r.Name == name {
			return r.Duration, true
		}
	}
	return 0, false
}

// MaxPoints is how many points a graph gets at most; longer ranges are
// averaged into buckets.
const MaxPoints = 360

// Point is one point of a server's graphs. Network values are bytes per
// second, worked out from Wings' cumulative counters.
type Point struct {
	T           time.Time `json:"t"`
	State       string    `json:"state"`
	CPU         float64   `json:"cpu"`
	Memory      int64     `json:"memory_bytes"`
	MemoryLimit int64     `json:"memory_limit_bytes"`
	Disk        int64     `json:"disk_bytes"`
	Rx          float64   `json:"rx_rate"`
	Tx          float64   `json:"tx_rate"`
}

// History reads a server's samples since `since` and returns at most
// maxPoints points, plus the time each point covers.
func History(ctx context.Context, db *sqlx.DB, serverID uint32, since, until time.Time, maxPoints int) ([]Point, time.Duration, error) {
	var rows []Sample
	// One sample before the range gives the first point a network rate.
	if err := db.SelectContext(ctx, &rows, `(SELECT * FROM (SELECT server_id, recorded_at, state, cpu, memory_bytes, memory_limit_bytes, disk_bytes, rx_bytes, tx_bytes, uptime_ms
		FROM phoenix_server_stats WHERE server_id = ? AND recorded_at < ? ORDER BY recorded_at DESC LIMIT 1) AS prev)
		UNION ALL
		(SELECT server_id, recorded_at, state, cpu, memory_bytes, memory_limit_bytes, disk_bytes, rx_bytes, tx_bytes, uptime_ms
		FROM phoenix_server_stats WHERE server_id = ? AND recorded_at >= ? AND recorded_at <= ?)
		ORDER BY recorded_at`, serverID, since, serverID, since, until); err != nil {
		return nil, 0, err
	}
	pts := Points(rows)
	// Drop the sample from before the range.
	for len(pts) > 0 && pts[0].T.Before(since) {
		pts = pts[1:]
	}
	return Bucket(pts, since, until, maxPoints)
}

// Points turns samples (oldest first) into points with network rates.
func Points(rows []Sample) []Point {
	out := make([]Point, len(rows))
	for i, s := range rows {
		p := Point{T: s.At.UTC(), State: s.State, CPU: s.CPU, Memory: s.MemoryBytes, MemoryLimit: s.MemoryLimitBytes, Disk: s.DiskBytes}
		if i > 0 {
			prev := rows[i-1]
			dt := s.At.Sub(prev.At).Seconds()
			p.Rx, p.Tx = rate(prev.RxBytes, s.RxBytes, dt), rate(prev.TxBytes, s.TxBytes, dt)
		}
		out[i] = p
	}
	return out
}

// rate is the change of a counter per second. A counter that went down was
// reset (the container restarted), so the rate is unknown and taken as 0.
func rate(prev, cur int64, dt float64) float64 {
	if dt <= 0 || cur < prev {
		return 0
	}
	return float64(cur-prev) / dt
}

// Bucket averages points into at most maxPoints buckets of equal length.
// It returns the points unchanged when there are few enough, with a step
// of 0.
func Bucket(pts []Point, since, until time.Time, maxPoints int) ([]Point, time.Duration, error) {
	if maxPoints <= 0 || len(pts) <= maxPoints {
		return pts, 0, nil
	}
	span := until.Sub(since)
	step := time.Duration(math.Ceil(float64(span)/float64(maxPoints)/float64(time.Second))) * time.Second
	if step < time.Second {
		step = time.Second
	}
	out := []Point{}
	var cur *Point
	var n float64
	var curIdx int64 = -1
	flush := func() {
		if cur == nil {
			return
		}
		cur.CPU /= n
		cur.Rx /= n
		cur.Tx /= n
		cur.Memory = int64(float64(cur.Memory) / n)
		cur.Disk = int64(float64(cur.Disk) / n)
		cur.CPU = math.Round(cur.CPU*100) / 100
		out = append(out, *cur)
	}
	for _, p := range pts {
		idx := int64(p.T.Sub(since) / step)
		if idx != curIdx {
			flush()
			curIdx = idx
			c := Point{T: since.Add(time.Duration(idx) * step).UTC(), State: p.State, MemoryLimit: p.MemoryLimit}
			cur, n = &c, 0
		}
		n++
		cur.CPU += p.CPU
		cur.Memory += p.Memory
		cur.Disk += p.Disk
		cur.Rx += p.Rx
		cur.Tx += p.Tx
		// The bucket shows the last state and limit it saw.
		cur.State, cur.MemoryLimit = p.State, p.MemoryLimit
	}
	flush()
	return out, step, nil
}
