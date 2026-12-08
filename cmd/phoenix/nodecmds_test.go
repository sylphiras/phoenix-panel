package main

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/nodes"
	"github.com/sylphiras/phoenix-panel/internal/testdb"
)

func TestNodeInputValidate(t *testing.T) {
	ok := nodeInput{name: "n", fqdn: "panel.example.com", scheme: "https", memory: 1, disk: 1, uploadSize: 100, listen: 8443, sftp: 2022, daemonBase: "/var/lib/pterodactyl/volumes"}
	if err := ok.validate(); err != nil {
		t.Fatal(err)
	}
	bad := ok
	bad.fqdn = "10.0.0.1"
	if bad.validate() == nil {
		t.Fatal("an IP address with https should be refused")
	}
	bad = ok
	bad.sftp = 8443
	if bad.validate() == nil {
		t.Fatal("equal daemon and SFTP ports should be refused")
	}
}

func TestCreateNodeConfiguration(t *testing.T) {
	db := testdb.Open(t, "cmd_nodes")
	ctx := context.Background()
	enc, err := laravel.New("base64:" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")))
	if err != nil {
		t.Fatal(err)
	}
	db.MustExec("INSERT INTO locations (id, short) VALUES (1, 'local')")
	loc, err := findLocation(ctx, db, "local")
	if err != nil || loc.ID != 1 {
		t.Fatalf("findLocation: %v %+v", err, loc)
	}
	n, err := createNode(ctx, db, enc, loc.ID, nodeInput{name: "this server", fqdn: "panel.example.com", scheme: "https", public: true, memory: 2048, disk: 10000, uploadSize: 100, listen: 8443, sftp: 2022, daemonBase: "/var/lib/pterodactyl/volumes"})
	if err != nil {
		t.Fatal(err)
	}
	if err := nodes.AssignAllocations(ctx, db, n.ID, "10.0.0.5", []string{"25565-25570"}, nil); err != nil {
		t.Fatal(err)
	}
	var count int
	db.Get(&count, "SELECT COUNT(*) FROM allocations WHERE node_id = ?", n.ID)
	if count != 6 {
		t.Fatalf("allocations = %d, want 6", count)
	}
	c, err := nodes.Configuration(ctx, db, enc, "https://panel.example.com/", n)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Token) != 64 || c.API.Port != 8443 || !c.API.SSL.Enabled || c.Remote != "https://panel.example.com" {
		t.Fatalf("unexpected configuration %+v", c)
	}
	out, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"uuid: " + n.UUID, "token_id: " + n.DaemonTokenID, "cert: /etc/letsencrypt/live/panel.example.com/fullchain.pem", "bind_port: 2022", "remote: https://panel.example.com"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("config.yml lacks %q:\n%s", want, out)
		}
	}
	found, err := findNode(ctx, db, n.UUID)
	if err != nil || found.ID != n.ID {
		t.Fatalf("findNode: %v", err)
	}
}
