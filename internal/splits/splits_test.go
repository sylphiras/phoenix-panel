package splits

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/databases"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/servers"
	"github.com/sylphiras/phoenix-panel/internal/settings"
	"github.com/sylphiras/phoenix-panel/internal/testdb"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

type fixture struct {
	db     *sqlx.DB
	svc    *Service
	parent *models.Server
	calls  *[]string
}

func setup(t *testing.T) *fixture {
	db := testdb.Open(t, "splits")
	enc, err := laravel.New("base64:" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	calls := []string{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)
	port, _ := strconv.Atoi(u.Port())
	token, _ := enc.EncryptString("token")

	db.MustExec("INSERT INTO locations (id, short) VALUES (1, 'here')")
	db.MustExec(`INSERT INTO nodes (id, uuid, public, name, location_id, fqdn, scheme, memory, disk, daemon_token_id, daemon_token, daemonListen, daemonSFTP, daemonBase)
		VALUES (1, 'n-uuid', 1, 'node', 1, ?, 'http', 32000, 100000, 'tokenid', ?, ?, 2022, '/srv')`, u.Hostname(), token, port)
	db.MustExec("INSERT INTO allocations (id, node_id, ip, port) VALUES (1, 1, '10.0.0.1', 25565), (2, 1, '10.0.0.2', 25566), (3, 1, '10.0.0.1', 25567)")
	db.MustExec("INSERT INTO nests (id, uuid, author, name) VALUES (1, 'nest-uuid', 'a@b.c', 'Minecraft')")
	db.MustExec(`INSERT INTO eggs (id, uuid, nest_id, author, name, docker_images, startup, script_container, script_entry)
		VALUES (1, 'egg1', 1, 'a@b.c', 'Paper', '{"Java 21":"ghcr.io/java:21"}', 'java -jar server.jar', 'alpine', 'ash'),
		       (2, 'egg2', 1, 'a@b.c', 'Forge', '{"Java 17":"ghcr.io/java:17","Java 21":"ghcr.io/java:21"}', 'java -jar forge.jar', 'alpine', 'ash')`)
	db.MustExec(`INSERT INTO egg_variables (id, egg_id, name, description, env_variable, default_value, user_viewable, user_editable, rules)
		VALUES (1, 1, 'Version', '', 'VERSION', 'latest', 1, 1, 'required|string')`)
	db.MustExec("INSERT INTO users (id, uuid, username, email, password, use_totp) VALUES (1, 'u-uuid', 'dana', 'dana@example.com', 'x', 0)")
	db.MustExec(`INSERT INTO servers (id, uuid, uuidShort, node_id, name, description, owner_id, memory, swap, disk, io, cpu, allocation_id, nest_id, egg_id, startup, image, database_limit, allocation_limit, backup_limit)
		VALUES (1, 'parent-uuid-0000', 'parent00', 1, 'Parent', '', 1, 8192, 0, 40000, 500, 400, 1, 1, 1, 'java -jar server.jar', 'ghcr.io/java:21', 3, 2, 5)`)
	db.MustExec("UPDATE allocations SET server_id = 1 WHERE id = 1")
	db.MustExec("INSERT INTO server_variables (server_id, variable_id, variable_value) VALUES (1, 1, '1.21.4')")

	store := settings.New(db)
	ctx := context.Background()
	for k, v := range map[string]string{KeyEnabled: "true", KeyMaxSplits: "2", KeyMinMemory: "1024", KeyMinDisk: "5000", KeyMinCPU: "50", KeyMaxMemory: "4096"} {
		if err := store.Set(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	srvSvc := &servers.Service{DB: db, Wings: &wings.Client{Enc: enc}, Databases: &databases.Manager{DB: db, Enc: enc}, Log: testdb.Log()}
	f := &fixture{db: db, svc: &Service{DB: db, Settings: store, Servers: srvSvc}, calls: &calls}
	f.parent = f.reload(t, 1)
	return f
}

func (f *fixture) reload(t *testing.T, id uint32) *models.Server {
	t.Helper()
	s, err := f.svc.Servers.Reload(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func wantDisplay(t *testing.T, err error, contains string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), contains) {
		t.Fatalf("error = %v, want it to mention %q", err, contains)
	}
}

func TestSplitAndMerge(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	// Limits are enforced.
	_, err := f.svc.Create(ctx, f.parent, Request{Name: "Too small", Memory: 512, Disk: 6000, CPU: 100})
	wantDisplay(t, err, "at least 1024 MB of memory")
	_, err = f.svc.Create(ctx, f.parent, Request{Name: "Too big", Memory: 5000, Disk: 6000, CPU: 100})
	wantDisplay(t, err, "At most 4096 MB")
	_, err = f.svc.Create(ctx, f.parent, Request{Name: "Too much CPU", Memory: 2048, Disk: 6000, CPU: 380})
	wantDisplay(t, err, "At most 350% CPU")
	_, err = f.svc.Create(ctx, f.parent, Request{Name: "Too many databases", Memory: 2048, Disk: 6000, CPU: 100, Databases: 4})
	wantDisplay(t, err, "spare databases")

	child, err := f.svc.Create(ctx, f.parent, Request{Name: "Lobby", Memory: 2048, Disk: 10000, CPU: 100, Databases: 1, Backups: 2})
	if err != nil {
		t.Fatal(err)
	}
	p := f.reload(t, 1)
	if p.Memory != 6144 || p.Disk != 30000 || p.CPU != 300 || *p.DatabaseLimit != 2 || p.BackupLimit != 3 {
		t.Errorf("parent after split = mem %d disk %d cpu %d db %v backups %d", p.Memory, p.Disk, p.CPU, *p.DatabaseLimit, p.BackupLimit)
	}
	c := f.reload(t, child.ID)
	if c.Memory != 2048 || c.Disk != 10000 || c.CPU != 100 || c.OwnerID != 1 || c.NodeID != 1 || c.EggID != 1 || c.Image != "ghcr.io/java:21" || *c.DatabaseLimit != 1 || c.BackupLimit != 2 {
		t.Errorf("child = %+v", c)
	}
	// The free port on the parent's IP is preferred.
	if c.AllocationID != 3 {
		t.Errorf("child allocation = %d, want 3", c.AllocationID)
	}
	var version string
	if err := f.db.Get(&version, "SELECT variable_value FROM server_variables WHERE server_id = ? AND variable_id = 1", c.ID); err != nil || version != "1.21.4" {
		t.Errorf("child VERSION = %q, %v", version, err)
	}
	children, err := f.svc.Children(ctx, 1)
	if err != nil || len(children) != 1 || children[0].Name != "Lobby" {
		t.Fatalf("children = %+v, %v", children, err)
	}
	if parent, err := f.svc.Parent(ctx, c.ID); err != nil || parent == nil || parent.ID != 1 {
		t.Fatalf("parent of child = %v, %v", parent, err)
	}

	// A split cannot be split again.
	_, err = f.svc.Create(ctx, c, Request{Name: "Nested", Memory: 1024, Disk: 5000, CPU: 50})
	wantDisplay(t, err, "cannot be split again")

	// A different egg of the same nest uses that egg's first image.
	other, err := f.svc.Create(ctx, p, Request{Name: "Modded", EggID: 2, Memory: 1024, Disk: 5000, CPU: 50})
	if err != nil {
		t.Fatal(err)
	}
	o := f.reload(t, other.ID)
	if o.EggID != 2 || o.Image != "ghcr.io/java:17" || o.Startup != "java -jar forge.jar" || o.AllocationID != 2 {
		t.Errorf("other egg split = egg %d image %q startup %q alloc %d", o.EggID, o.Image, o.Startup, o.AllocationID)
	}

	// The maximum number of splits is enforced.
	_, err = f.svc.Create(ctx, f.reload(t, 1), Request{Name: "Third", Memory: 1024, Disk: 5000, CPU: 50})
	wantDisplay(t, err, "most splits allowed (2)")

	// Merging back returns the resources.
	if _, err := f.svc.Remove(ctx, f.reload(t, 1), child.UUIDShort); err != nil {
		t.Fatal(err)
	}
	p = f.reload(t, 1)
	if p.Memory != 7168 || p.Disk != 35000 || p.CPU != 350 || *p.DatabaseLimit != 3 || p.BackupLimit != 5 {
		t.Errorf("parent after merge = mem %d disk %d cpu %d db %v backups %d", p.Memory, p.Disk, p.CPU, *p.DatabaseLimit, p.BackupLimit)
	}
	var n int
	_ = f.db.Get(&n, "SELECT COUNT(*) FROM servers WHERE id = ?", child.ID)
	if n != 0 {
		t.Error("merged child still exists")
	}
	// Only children of this server can be merged.
	if _, err := f.svc.Remove(ctx, f.reload(t, 1), "parent00"); err == nil {
		t.Error("removing a non-child succeeded")
	}
}

func TestSplitDisabledAndUnlimited(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if err := f.svc.Settings.Set(ctx, KeyEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.Create(ctx, f.parent, Request{Name: "x", Memory: 1024, Disk: 5000, CPU: 50})
	wantDisplay(t, err, "turned off")

	if err := f.svc.Settings.Set(ctx, KeyEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	f.db.MustExec("UPDATE servers SET memory = 0 WHERE id = 1")
	_, err = f.svc.Create(ctx, f.reload(t, 1), Request{Name: "x", Memory: 1024, Disk: 5000, CPU: 50})
	wantDisplay(t, err, "unlimited memory or disk")

	// Unlimited CPU: the split gets a CPU limit and the parent keeps none.
	f.db.MustExec("UPDATE servers SET memory = 8192, cpu = 0 WHERE id = 1")
	child, err := f.svc.Create(ctx, f.reload(t, 1), Request{Name: "x", Memory: 1024, Disk: 5000, CPU: 150})
	if err != nil {
		t.Fatal(err)
	}
	if p := f.reload(t, 1); p.CPU != 0 || p.Memory != 7168 {
		t.Errorf("parent = cpu %d mem %d", p.CPU, p.Memory)
	}
	if c := f.reload(t, child.ID); c.CPU != 150 {
		t.Errorf("child cpu = %d", c.CPU)
	}
}

func TestFirstImage(t *testing.T) {
	if got := firstImage(models.JSON(`{"B":"img/b","A":"img/a"}`)); got != "img/b" {
		t.Errorf("object: %q", got)
	}
	if got := firstImage(models.JSON(`["img/x"]`)); got != "img/x" {
		t.Errorf("list: %q", got)
	}
}
