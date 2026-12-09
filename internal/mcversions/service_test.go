package mcversions

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/backups"
	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/settings"
	"github.com/sylphiras/phoenix-panel/internal/testdb"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

// catalogServer serves a small MCJars-shaped catalog.
func catalogServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	versions := `{"success":true,"builds":{
		"1.20.1":{"type":"RELEASE","supported":true,"java":17,"builds":3,"created":"2023-06-12T00:00:00","latest":` + mustJSON(forgeLatest("1.20.1")) + `},
		"1.21.4":{"type":"RELEASE","supported":true,"java":21,"builds":2,"created":"2024-12-03T00:00:00","latest":` + mustJSON(paperLatest("1.21.4", 232)) + `}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		switch r.URL.Path {
		case "/api/v2/builds/PAPER", "/api/v2/builds/FORGE":
			io.WriteString(w, versions)
		case "/api/v2/builds/PAPER/1.21.4":
			io.WriteString(w, `{"success":true,"builds":[`+mustJSON(paperLatest("1.21.4", 232))+`,`+mustJSON(paperLatest("1.21.4", 231))+`]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func paperLatest(version string, n uint64) Build {
	b := paperBuild()
	b.ID, b.Name, b.VersionID = n, "#"+strconv.FormatUint(n, 10), version
	return b
}

func forgeLatest(version string) Build {
	b := forgeBuild()
	b.VersionID = version
	return b
}

func TestCatalogVersionsNewestFirstAndCached(t *testing.T) {
	var hits atomic.Int32
	cs := catalogServer(t, &hits)
	c := &Catalog{BaseURL: func(context.Context) string { return cs.URL + "/" }}
	ctx := context.Background()
	list, err := c.Versions(ctx, "PAPER")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "1.21.4" || list[1].ID != "1.20.1" || list[0].Java != 21 || list[0].Latest.ID != 232 {
		t.Fatalf("unexpected versions %+v", list)
	}
	if _, err := c.Versions(ctx, "PAPER"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("catalog was asked %d times, want 1", hits.Load())
	}
	builds, err := c.Builds(ctx, "PAPER", "1.21.4")
	if err != nil || len(builds) != 2 || builds[1].ID != 231 {
		t.Fatalf("builds %+v, %v", builds, err)
	}
	if _, err := c.Version(ctx, "PAPER", "1.0"); err == nil {
		t.Fatal("an unknown version was found")
	}
	if _, err := c.Versions(ctx, "QUILT"); err == nil {
		t.Fatal("an unknown loader answered")
	}
}

type fixture struct {
	db     *sqlx.DB
	svc    *Service
	server *models.Server
	node   *models.Node

	mu    sync.Mutex
	calls []string
	state string
}

func (f *fixture) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func setup(t *testing.T) *fixture {
	db := testdb.Open(t, "mcversions")
	enc, err := laravel.New("base64:" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{db: db, state: "offline"}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		state := f.state
		if r.Method != http.MethodGet {
			f.calls = append(f.calls, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/servers/srv-uuid")+" "+strings.TrimSpace(string(body)))
		}
		f.mu.Unlock()
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"state":"`+state+`"}`)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)
	port, _ := strconv.Atoi(u.Port())
	token, _ := enc.EncryptString("token")

	db.MustExec("INSERT INTO locations (id, short) VALUES (1, 'here')")
	db.MustExec(`INSERT INTO nodes (id, uuid, public, name, location_id, fqdn, scheme, memory, disk, daemon_token_id, daemon_token, daemonListen, daemonSFTP, daemonBase)
		VALUES (1, 'n-uuid', 1, 'node', 1, ?, 'http', 32000, 100000, 'tokenid', ?, ?, 2022, '/srv')`, u.Hostname(), token, port)
	db.MustExec("INSERT INTO allocations (id, node_id, ip, port) VALUES (1, 1, '10.0.0.1', 25565)")
	db.MustExec("INSERT INTO nests (id, uuid, author, name) VALUES (1, 'nest-uuid', 'a@b.c', 'Minecraft')")
	db.MustExec(`INSERT INTO eggs (id, uuid, nest_id, author, name, docker_images, startup, script_container, script_entry)
		VALUES (1, 'egg1', 1, 'a@b.c', 'Paper', '{"Java 17":"ghcr.io/pterodactyl/yolks:java_17","Java 21":"ghcr.io/pterodactyl/yolks:java_21"}', 'java -jar {{SERVER_JARFILE}}', 'alpine', 'ash'),
		       (2, 'egg2', 1, 'a@b.c', 'Bedrock', '{"Bedrock":"ghcr.io/bedrock"}', './bedrock_server', 'alpine', 'ash')`)
	db.MustExec(`INSERT INTO egg_variables (id, egg_id, name, description, env_variable, default_value, user_viewable, user_editable, rules)
		VALUES (1, 1, 'Server Jar File', '', 'SERVER_JARFILE', 'server.jar', 1, 1, 'required|string')`)
	db.MustExec("INSERT INTO users (id, uuid, username, email, password, use_totp) VALUES (1, 'u-uuid', 'dana', 'dana@example.com', 'x', 0)")
	db.MustExec(`INSERT INTO servers (id, uuid, uuidShort, node_id, name, description, owner_id, memory, swap, disk, io, cpu, allocation_id, nest_id, egg_id, startup, image, database_limit, allocation_limit, backup_limit)
		VALUES (1, 'srv-uuid', 'srv00000', 1, 'Survival', '', 1, 4096, 0, 20000, 500, 200, 1, 1, 1, 'java -jar {{SERVER_JARFILE}}', 'ghcr.io/pterodactyl/yolks:java_17', 0, 1, 2)`)
	db.MustExec("INSERT INTO server_variables (server_id, variable_id, variable_value) VALUES (1, 1, 'paper.jar')")

	cs := catalogServer(t, nil)
	store := settings.New(db)
	wc := &wings.Client{Enc: enc}
	f.svc = &Service{
		DB: db, Wings: wc, Settings: store, Log: testdb.Log(), PollInterval: 20 * time.Millisecond, BackupTimeout: 5 * time.Second,
		Backups: &backups.Service{DB: db, Wings: wc},
		Catalog: &Catalog{BaseURL: func(context.Context) string { return cs.URL }},
	}
	f.server, f.node = &models.Server{}, &models.Node{}
	if err := db.Get(f.server, "SELECT * FROM servers WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if err := db.Get(f.node, "SELECT * FROM nodes WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSwitchWithBackup(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	started, err := f.svc.Start(ctx, f.server, f.node, Request{Loader: "paper", Version: "1.21.4", Backup: true, ChangeImage: true, UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	c := started.Change
	if c.Status != StatusBackup || c.BackupUUID == nil || c.BuildName != "#232" || c.Loader != "PAPER" || started.JavaWarning != nil {
		t.Fatalf("unexpected change %+v", c)
	}
	time.Sleep(100 * time.Millisecond)
	if calls := f.Calls(); len(calls) != 1 || !strings.HasPrefix(calls[0], "POST /backup ") {
		t.Fatalf("files changed before the backup finished: %v", calls)
	}
	f.db.MustExec("UPDATE backups SET is_successful = 1, completed_at = NOW() WHERE uuid = ?", *c.BackupUUID)
	f.svc.Wait()

	done, err := f.svc.Get(ctx, 1, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != StatusDone || done.FinishedAt == nil || done.Username == nil || *done.Username != "dana" {
		t.Fatalf("switch did not finish: %+v", done)
	}
	calls := f.Calls()[1:]
	want := []string{
		`POST /files/delete {"files":["unix_args.txt"],"root":"/"}`,
		`POST /files/pull {"file_name":"server.jar","foreground":true,"root":"/","url":"https://fill-data.papermc.io/v1/objects/abc/paper-1.21.4-120.jar","use_header":false}`,
		`POST /files/pull {"file_name":"original.jar","foreground":true,"root":"/cache","url":"https://piston-data.mojang.com/v1/objects/def/server.jar","use_header":false}`,
		`POST /files/delete {"files":["paper.jar"],"root":"/"}`,
		`PUT /files/rename {"files":[{"from":"server.jar","to":"paper.jar"}],"root":"/"}`,
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("wings calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	var image string
	f.db.Get(&image, "SELECT image FROM servers WHERE id = 1")
	if image != "ghcr.io/pterodactyl/yolks:java_21" {
		t.Fatalf("image is %s", image)
	}
	cur, err := f.svc.Current(ctx, 1)
	if err != nil || cur == nil || cur.ID != c.ID {
		t.Fatalf("current %+v, %v", cur, err)
	}
}

func TestSwitchStopsWhenBackupFails(t *testing.T) {
	f := setup(t)
	started, err := f.svc.Start(context.Background(), f.server, f.node, Request{Loader: "PAPER", Version: "1.21.4", BuildID: 231, Backup: true})
	if err != nil {
		t.Fatal(err)
	}
	if started.Change.BuildName != "#231" {
		t.Fatalf("picked build %s", started.Change.BuildName)
	}
	f.db.MustExec("UPDATE backups SET is_successful = 0, completed_at = NOW() WHERE uuid = ?", *started.Change.BackupUUID)
	f.svc.Wait()
	c, _ := f.svc.Get(context.Background(), 1, started.Change.ID)
	if c.Status != StatusFailed || c.Error == nil || !strings.Contains(*c.Error, "backup failed") {
		t.Fatalf("unexpected change %+v", c)
	}
	if calls := f.Calls(); len(calls) != 1 {
		t.Fatalf("files changed after a failed backup: %v", calls)
	}
}

func TestSwitchChecks(t *testing.T) {
	f := setup(t)
	ctx := context.Background()

	f.state = "running"
	if _, err := f.svc.Start(ctx, f.server, f.node, Request{Loader: "PAPER", Version: "1.21.4"}); err == nil || !strings.Contains(err.Error(), "Stop the server") {
		t.Fatalf("a running server was switched: %v", err)
	}
	f.state = "offline"
	for _, req := range []Request{{Loader: "SPIGOT", Version: "1.21.4"}, {Loader: "PAPER", Version: "1.0"}, {Loader: "PAPER", Version: "1.21.4", BuildID: 99}} {
		if _, err := f.svc.Start(ctx, f.server, f.node, req); err == nil {
			t.Fatalf("request %+v was accepted", req)
		}
	}

	// Without permission to change the image, the image stays and the
	// user is told about Java.
	started, err := f.svc.Start(ctx, f.server, f.node, Request{Loader: "PAPER", Version: "1.21.4"})
	if err != nil {
		t.Fatal(err)
	}
	if started.JavaWarning == nil || started.Change.Image != nil {
		t.Fatalf("expected a Java warning: %+v", started)
	}
	f.svc.Wait()

	// A second switch while one runs is refused.
	f.db.MustExec("UPDATE phoenix_version_changes SET status = ?, updated_at = NOW()", StatusInstalling)
	if _, err := f.svc.Start(ctx, f.server, f.node, Request{Loader: "PAPER", Version: "1.21.4"}); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("a second switch started: %v", err)
	}
	// An old unfinished switch counts as interrupted.
	f.db.MustExec("UPDATE phoenix_version_changes SET updated_at = NOW() - INTERVAL 2 HOUR")
	if _, err := f.svc.Start(ctx, f.server, f.node, Request{Loader: "PAPER", Version: "1.21.4"}); err != nil {
		t.Fatal(err)
	}
	f.svc.Wait()

	// Eggs without SERVER_JARFILE are not Minecraft Java servers.
	f.server.EggID = 2
	if _, err := f.svc.JarFile(ctx, f.server); err == nil {
		t.Fatal("an egg without SERVER_JARFILE was accepted")
	}
	// Turned off by an admin.
	f.svc.Settings.Set(ctx, KeyEnabled, "false")
	f.server.EggID = 1
	if _, err := f.svc.Start(ctx, f.server, f.node, Request{Loader: "PAPER", Version: "1.21.4"}); err == nil {
		t.Fatal("a switch started while the feature is off")
	}
}
