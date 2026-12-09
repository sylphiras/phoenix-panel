package domains

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/settings"
	"github.com/sylphiras/phoenix-panel/internal/testdb"
)

func TestResolveTarget(t *testing.T) {
	alias := func(s string) *string { return &s }
	cases := []struct {
		name      string
		ip        string
		alias     *string
		fqdn      string
		wantType  string
		wantValue string
	}{
		{"public ip", "203.0.113.5", nil, "node.example.com", "A", "203.0.113.5"},
		{"alias wins", "10.0.0.5", alias("198.51.100.7"), "node.example.com", "A", "198.51.100.7"},
		{"any ip uses fqdn host", "0.0.0.0", nil, "node.example.com", "CNAME", "node.example.com"},
		{"fqdn ip", "0.0.0.0", nil, "198.51.100.9", "A", "198.51.100.9"},
		{"private ip, hostname node", "192.168.1.10", nil, "Node.Example.com.", "CNAME", "node.example.com"},
		{"private only", "192.168.1.10", nil, "localhost", "A", "192.168.1.10"},
		{"ipv6", "2001:db8::1", nil, "node.example.com", "AAAA", "2001:db8::1"},
		{"hostname alias", "0.0.0.0", alias("play.host.net"), "127.0.0.1", "CNAME", "play.host.net"},
	}
	for _, c := range cases {
		got, err := ResolveTarget(c.ip, c.alias, 25565, c.fqdn)
		if err != nil || got.Type != c.wantType || got.Value != c.wantValue || got.Port != 25565 {
			t.Errorf("%s: got %+v, %v", c.name, got, err)
		}
	}
	if _, err := ResolveTarget("0.0.0.0", nil, 1, "127.0.0.1"); err == nil {
		t.Error("expected an error without any usable address")
	}
}

func TestValidSubdomain(t *testing.T) {
	for _, ok := range []string{"play", "mc-1", "a", "survival2"} {
		if err := ValidSubdomain(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-play", "play-", "Play", "a.b", "www", "mail", "pl_ay", strings.Repeat("a", 64)} {
		if ValidSubdomain(bad) == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if !ValidDomain("example.com") || !ValidDomain("mc.example.co.uk") || ValidDomain("localhost") || ValidDomain("-x.com") {
		t.Error("ValidDomain")
	}
}

// fakeCloudflare is a small in-memory Cloudflare API.
type fakeCloudflare struct {
	mu      sync.Mutex
	token   string
	records map[string]map[string]any
	next    int
}

func (f *fakeCloudflare) handler(t *testing.T) http.Handler {
	r := chi.NewRouter()
	reply := func(w http.ResponseWriter, code int, result any, errs ...string) {
		list := []map[string]any{}
		for _, e := range errs {
			list = append(list, map[string]any{"code": 1000, "message": e})
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": code < 300, "errors": list, "result": result,
			"result_info": map[string]any{"page": 1, "total_pages": 1}})
	}
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+f.token {
				reply(w, 403, nil, "Authentication error")
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/zones", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") == "example.com" {
			reply(w, 200, []map[string]any{{"id": "zone1", "name": "example.com"}})
			return
		}
		reply(w, 200, []any{})
	})
	r.Get("/zones/zone1/dns_records", func(w http.ResponseWriter, r *http.Request) {
		out := []any{}
		for _, rec := range f.records {
			out = append(out, rec)
		}
		reply(w, 200, out)
	})
	save := func(w http.ResponseWriter, r *http.Request, id string) {
		var rec map[string]any
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		if rec["type"] == "SRV" {
			if rec["data"] == nil || rec["content"] != nil {
				reply(w, 400, nil, "SRV records need data")
				return
			}
		}
		rec["id"] = id
		f.records[id] = rec
		reply(w, 200, rec)
	}
	r.Post("/zones/zone1/dns_records", func(w http.ResponseWriter, r *http.Request) {
		f.next++
		save(w, r, "rec"+strconv.Itoa(f.next))
	})
	r.Put("/zones/zone1/dns_records/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if f.records[id] == nil {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":81044,"message":"Record does not exist."}]}`))
			return
		}
		save(w, r, id)
	})
	r.Delete("/zones/zone1/dns_records/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		if f.records[id] == nil {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":81044,"message":"Record does not exist."}]}`))
			return
		}
		delete(f.records, id)
		reply(w, 200, map[string]any{"id": id})
	})
	return r
}

func newFake(t *testing.T) (*fakeCloudflare, *httptest.Server) {
	f := &fakeCloudflare{token: "secret", records: map[string]map[string]any{}}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	return f, srv
}

func TestCloudflare(t *testing.T) {
	f, srv := newFake(t)
	ctx := context.Background()
	p, _ := NewProvider("cloudflare", "secret", srv.URL, nil)
	if id, err := p.Zone(ctx, "example.com"); err != nil || id != "zone1" {
		t.Fatalf("zone = %q, %v", id, err)
	}
	if _, err := p.Zone(ctx, "other.com"); err == nil {
		t.Error("unknown zone should fail")
	}
	bad, _ := NewProvider("cloudflare", "wrong", srv.URL, nil)
	if _, err := bad.Zone(ctx, "example.com"); err == nil || !strings.Contains(err.Error(), "Authentication error") {
		t.Errorf("bad token: %v", err)
	}
	port := 25570
	rec, err := p.Create(ctx, "zone1", Record{Type: "SRV", Name: "_minecraft._tcp.play.example.com", Content: "play.example.com", Port: &port, Priority: ptr(0), Weight: ptr(5)})
	if err != nil || rec.ID == "" || rec.Content != "play.example.com" || *rec.Port != 25570 {
		t.Fatalf("create srv = %+v, %v", rec, err)
	}
	a, err := p.Create(ctx, "zone1", Record{Type: "A", Name: "play.example.com", Content: "203.0.113.5", Proxied: true})
	if err != nil || !a.Proxied || a.TTL != 1 {
		t.Fatalf("create a = %+v, %v", a, err)
	}
	list, err := p.List(ctx, "zone1")
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if _, err := p.Update(ctx, "zone1", Record{ID: "nope", Type: "A", Name: "x.example.com", Content: "1.2.3.4"}); !errors.Is(err, ErrRecordNotFound) {
		t.Errorf("update missing = %v", err)
	}
	if err := p.Delete(ctx, "zone1", a.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.Delete(ctx, "zone1", a.ID); err != nil {
		t.Errorf("deleting twice = %v", err)
	}
	if len(f.records) != 1 {
		t.Errorf("records = %v", f.records)
	}
}

func setup(t *testing.T) (*Service, *sqlx.DB, *fakeCloudflare) {
	db := testdb.Open(t, "domains")
	key := make([]byte, 32)
	enc, err := laravel.New("base64:" + base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	f, srv := newFake(t)
	s := &Service{DB: db, Enc: enc, Settings: settings.New(db), Log: testdb.Log(),
		Provider: func(id, cred string) (Provider, error) { return NewProvider(id, cred, srv.URL, nil) }}
	db.MustExec("INSERT INTO locations (id, short) VALUES (1, 'here')")
	db.MustExec(`INSERT INTO nodes (id, uuid, public, name, location_id, fqdn, scheme, memory, disk, daemon_token_id, daemon_token, daemonListen, daemonSFTP, daemonBase)
		VALUES (1, 'n-uuid', 1, 'node', 1, 'node.example.net', 'https', 32000, 100000, 'tokenid', 'token', 8080, 2022, '/srv')`)
	db.MustExec("INSERT INTO allocations (id, node_id, ip, port) VALUES (1, 1, '203.0.113.5', 25570), (2, 1, '0.0.0.0', 25571)")
	db.MustExec("INSERT INTO nests (id, uuid, author, name) VALUES (1, 'nest-uuid', 'a@b.c', 'Minecraft')")
	db.MustExec(`INSERT INTO eggs (id, uuid, nest_id, author, name, docker_images, startup, script_container, script_entry)
		VALUES (1, 'egg1', 1, 'a@b.c', 'Paper', '{}', 'java', 'alpine', 'ash')`)
	db.MustExec("INSERT INTO users (id, uuid, username, email, password, use_totp) VALUES (1, 'u-uuid', 'dana', 'dana@example.com', 'x', 0)")
	db.MustExec(`INSERT INTO servers (id, uuid, uuidShort, node_id, name, description, owner_id, memory, swap, disk, io, cpu, allocation_id, nest_id, egg_id, startup, image)
		VALUES (1, 'aaaa', 'aaaa0000', 1, 'Survival', '', 1, 1024, 0, 1000, 500, 100, 1, 1, 1, 'java', 'img')`)
	db.MustExec(`UPDATE allocations SET server_id = 1`)
	return s, db, f
}

func do(t *testing.T, h http.Handler, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestServerDomains(t *testing.T) {
	s, db, f := setup(t)
	ctx := context.Background()
	admin := chi.NewRouter()
	admin.Route("/admin", s.AdminRoutes)
	var events []string
	admin.Route("/server", func(r chi.Router) {
		s.ServerRoutes(r, func(*http.Request) (Access, error) { return Access{ServerID: 1, Write: true}, nil },
			func(_ *http.Request, e, n string) { events = append(events, e+" "+n) })
	})

	if code, out := do(t, admin, "POST", "/admin/zones", `{"domain":"example.com","provider":"cloudflare","credential":"wrong"}`); code != 400 && code != 500 && code != 422 {
		t.Fatalf("bad credential = %d %v", code, out)
	}
	if code, out := do(t, admin, "POST", "/admin/zones", `{"domain":"Example.com.","provider":"cloudflare","credential":"secret"}`); code != 200 {
		t.Fatalf("store zone = %d %v", code, out)
	}
	var z Zone
	if err := db.Get(&z, "SELECT * FROM phoenix_dns_zones"); err != nil || z.Domain != "example.com" || z.ProviderZoneID != "zone1" || z.Credential == "secret" {
		t.Fatalf("zone = %+v %v", z, err)
	}

	// Taken at the provider already.
	f.records["manual"] = map[string]any{"id": "manual", "type": "A", "name": "taken.example.com", "content": "1.1.1.1", "ttl": 1}
	if code, out := do(t, admin, "POST", "/server", `{"zone_id":`+strconv.Itoa(int(z.ID))+`,"subdomain":"taken"}`); code != 422 {
		t.Errorf("taken = %d %v", code, out)
	}
	if code, out := do(t, admin, "POST", "/server", `{"zone_id":`+strconv.Itoa(int(z.ID))+`,"subdomain":"www"}`); code != 422 {
		t.Errorf("reserved = %d %v", code, out)
	}

	code, out := do(t, admin, "POST", "/server", `{"zone_id":`+strconv.Itoa(int(z.ID))+`,"subdomain":"play","srv_service":"minecraft"}`)
	if code != 200 {
		t.Fatalf("create = %d %v", code, out)
	}
	d := out["data"].(map[string]any)
	if d["name"] != "play.example.com" || d["status"] != "active" || d["address"] != "203.0.113.5:25570" || d["record_type"] != "A" {
		t.Errorf("domain = %v", d)
	}
	if len(f.records) != 3 {
		t.Fatalf("records = %v", f.records)
	}
	var srvRec map[string]any
	for _, r := range f.records {
		if r["type"] == "SRV" {
			srvRec = r
		}
	}
	data := srvRec["data"].(map[string]any)
	if srvRec["name"] != "_minecraft._tcp.play.example.com" || data["target"] != "play.example.com" || data["port"] != float64(25570) {
		t.Errorf("srv = %v", srvRec)
	}
	if len(events) != 1 || events[0] != "create play.example.com" {
		t.Errorf("events = %v", events)
	}
	if code, _ := do(t, admin, "POST", "/server", `{"zone_id":`+strconv.Itoa(int(z.ID))+`,"subdomain":"play"}`); code != 422 {
		t.Errorf("duplicate = %d", code)
	}

	// Managed records can't be edited from the record editor.
	code, out = do(t, admin, "GET", "/admin/zones/"+strconv.Itoa(int(z.ID))+"/records", "")
	if code != 200 {
		t.Fatalf("records = %d %v", code, out)
	}
	managed := 0
	for _, r := range out["data"].(map[string]any)["records"].([]any) {
		rec := r.(map[string]any)
		if rec["managed_by"] != nil {
			managed++
			if code, _ := do(t, admin, "DELETE", "/admin/zones/"+strconv.Itoa(int(z.ID))+"/records/"+rec["id"].(string), ""); code == 204 {
				t.Error("deleting a managed record should be refused")
			}
		}
	}
	if managed != 2 {
		t.Errorf("managed = %d", managed)
	}
	if code, out := do(t, admin, "POST", "/admin/zones/"+strconv.Itoa(int(z.ID))+"/records", `{"type":"TXT","name":"@","content":"hello"}`); code != 200 {
		t.Errorf("txt = %d %v", code, out)
	}
	if code, _ := do(t, admin, "POST", "/admin/zones/"+strconv.Itoa(int(z.ID))+"/records", `{"type":"A","name":"x","content":"not-an-ip"}`); code != 422 {
		t.Errorf("bad A = %d", code)
	}

	// The server moves to an allocation without a public IP: Check points
	// the domain at the node's host name instead.
	db.MustExec("UPDATE servers SET allocation_id = 2")
	s.Check(ctx)
	var row Domain
	if err := db.Get(&row, "SELECT * FROM phoenix_server_domains"); err != nil {
		t.Fatal(err)
	}
	if *row.RecordType != "CNAME" || *row.RecordTarget != "node.example.net" || *row.SRVPort != 25571 || row.LastError != nil {
		t.Errorf("after move = %+v", row)
	}
	for _, r := range f.records {
		if r["type"] == "SRV" && r["data"].(map[string]any)["target"] != "node.example.net" {
			t.Errorf("srv after move = %v", r)
		}
	}

	// Zones in use can't be deleted.
	if code, _ := do(t, admin, "DELETE", "/admin/zones/"+strconv.Itoa(int(z.ID)), ""); code == 204 {
		t.Error("deleting a zone in use should be refused")
	}

	// Deleting the server removes its records.
	db.MustExec("UPDATE allocations SET server_id = NULL")
	db.MustExec("DELETE FROM servers")
	s.Check(ctx)
	var n int
	_ = db.Get(&n, "SELECT COUNT(*) FROM phoenix_server_domains")
	if n != 0 || len(f.records) != 2 { // the manual A and the TXT record stay
		t.Errorf("after delete: rows %d, records %v", n, f.records)
	}
	if code, _ := do(t, admin, "DELETE", "/admin/zones/"+strconv.Itoa(int(z.ID)), ""); code != 204 {
		t.Errorf("delete zone = %d", code)
	}
}
