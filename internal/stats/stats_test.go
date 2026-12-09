package stats

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/settings"
	"github.com/sylphiras/phoenix-panel/internal/testdb"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

const wingsServers = `[
 {"state":"running","configuration":{"uuid":"aaaa"},"utilization":{"memory_bytes":1048576,"memory_limit_bytes":2097152,"cpu_absolute":55.5,"disk_bytes":10,"uptime":60000,"network":{"rx_bytes":1000,"tx_bytes":2000}}},
 {"configuration":{"uuid":"bbbb"},"utilization":{"state":"offline","cpu_absolute":-1}},
 {"state":"running","configuration":{"uuid":"unknown"},"utilization":{}}
]`

func TestParse(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 600, time.UTC)
	got := Parse([]byte(wingsServers), map[string]uint32{"aaaa": 1, "bbbb": 2}, at)
	if len(got) != 2 {
		t.Fatalf("samples = %+v", got)
	}
	a := got[0]
	if a.ServerID != 1 || a.State != "running" || a.CPU != 55.5 || a.MemoryBytes != 1048576 || a.MemoryLimitBytes != 2097152 ||
		a.RxBytes != 1000 || a.TxBytes != 2000 || a.UptimeMS != 60000 || !a.At.Equal(at.Truncate(time.Second)) || !a.Running() {
		t.Errorf("first = %+v", a)
	}
	if b := got[1]; b.State != "offline" || b.CPU != 0 || b.Running() {
		t.Errorf("second = %+v", b)
	}
	if Parse([]byte("not json"), nil, at) != nil {
		t.Error("bad JSON should give no samples")
	}
}

func TestPointsAndBucket(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []Sample{
		{At: t0, CPU: 10, RxBytes: 0, TxBytes: 0, State: "running"},
		{At: t0.Add(10 * time.Second), CPU: 20, RxBytes: 1000, TxBytes: 500, State: "running"},
		// Counter reset after a restart.
		{At: t0.Add(20 * time.Second), CPU: 30, RxBytes: 10, TxBytes: 10, State: "running"},
		{At: t0.Add(30 * time.Second), CPU: 40, RxBytes: 110, TxBytes: 10, State: "offline"},
	}
	pts := Points(rows)
	if pts[0].Rx != 0 || pts[1].Rx != 100 || pts[1].Tx != 50 || pts[2].Rx != 0 || pts[3].Rx != 10 {
		t.Errorf("rates = %+v", pts)
	}
	same, step, _ := Bucket(pts, t0, t0.Add(40*time.Second), 10)
	if len(same) != 4 || step != 0 {
		t.Errorf("few points should not be bucketed: %d %v", len(same), step)
	}
	b, step, _ := Bucket(pts, t0, t0.Add(40*time.Second), 2)
	if step != 20*time.Second || len(b) != 2 {
		t.Fatalf("buckets = %+v step %v", b, step)
	}
	if b[0].CPU != 15 || b[1].CPU != 35 || b[1].State != "offline" || !b[1].T.Equal(t0.Add(20*time.Second)) {
		t.Errorf("buckets = %+v", b)
	}
}

func TestCollectAndHistory(t *testing.T) {
	db := testdb.Open(t, "stats")
	enc, err := laravel.New("base64:" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(wingsServers))
	}))
	defer fake.Close()
	u, _ := url.Parse(fake.URL)
	port, _ := strconv.Atoi(u.Port())
	token, _ := enc.EncryptString("token")
	db.MustExec("INSERT INTO locations (id, short) VALUES (1, 'here')")
	db.MustExec(`INSERT INTO nodes (id, uuid, public, name, location_id, fqdn, scheme, memory, disk, daemon_token_id, daemon_token, daemonListen, daemonSFTP, daemonBase)
		VALUES (1, 'n-uuid', 1, 'node', 1, ?, 'http', 32000, 100000, 'tokenid', ?, ?, 2022, '/srv')`, u.Hostname(), token, port)
	db.MustExec("INSERT INTO allocations (id, node_id, ip, port) VALUES (1, 1, '10.0.0.1', 25565), (2, 1, '10.0.0.1', 25566)")
	db.MustExec("INSERT INTO nests (id, uuid, author, name) VALUES (1, 'nest-uuid', 'a@b.c', 'Minecraft')")
	db.MustExec(`INSERT INTO eggs (id, uuid, nest_id, author, name, docker_images, startup, script_container, script_entry)
		VALUES (1, 'egg1', 1, 'a@b.c', 'Paper', '{}', 'java', 'alpine', 'ash')`)
	db.MustExec("INSERT INTO users (id, uuid, username, email, password, use_totp) VALUES (1, 'u-uuid', 'dana', 'dana@example.com', 'x', 0)")
	db.MustExec(`INSERT INTO servers (id, uuid, uuidShort, node_id, name, description, owner_id, memory, swap, disk, io, cpu, allocation_id, nest_id, egg_id, startup, image)
		VALUES (1, 'aaaa', 'aaaa0000', 1, 'One', '', 1, 1024, 0, 1000, 500, 100, 1, 1, 1, 'java', 'img'),
		       (2, 'bbbb', 'bbbb0000', 1, 'Two', '', 1, 1024, 0, 1000, 500, 100, 2, 1, 1, 'java', 'img')`)

	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	var got []Sample
	c := &Collector{DB: db, Wings: &wings.Client{Enc: enc}, Settings: settings.New(db), Log: testdb.Log(), Now: func() time.Time { return now },
		OnSamples: func(_ context.Context, _ *models.Node, s []Sample) { got = s }}
	ctx := context.Background()
	var n models.Node
	if err := db.Get(&n, "SELECT * FROM nodes WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if err := c.Collect(ctx, &n); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("hook got %d samples", len(got))
	}
	// An old sample to prune, and one a minute later.
	db.MustExec("INSERT INTO phoenix_server_stats (server_id, recorded_at, state, cpu, rx_bytes) VALUES (1, ?, 'running', 1, 0), (1, ?, 'running', 70.5, 7000)",
		now.Add(-30*24*time.Hour), now.Add(time.Minute))
	if err := c.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	var total int
	_ = db.Get(&total, "SELECT COUNT(*) FROM phoenix_server_stats")
	if total != 3 {
		t.Errorf("rows after prune = %d, want 3", total)
	}
	pts, step, err := History(ctx, db, 1, now.Add(-time.Hour), now.Add(time.Hour), MaxPoints)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 2 || step != 0 || pts[0].CPU != 55.5 || pts[1].CPU != 70.5 || pts[1].Rx != 100 {
		t.Errorf("history = %+v", pts)
	}
	// The sample before the range only gives the first point its rate.
	pts, _, _ = History(ctx, db, 1, now.Add(30*time.Second), now.Add(time.Hour), MaxPoints)
	if len(pts) != 1 || pts[0].Rx != 100 {
		t.Errorf("history after start = %+v", pts)
	}
}
