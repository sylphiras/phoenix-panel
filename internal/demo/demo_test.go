package demo

import (
	"slices"
	"testing"

	"github.com/sylphiras/phoenix-panel/internal/models"
)

// Addresses from the documentation ranges (RFC 5737), never a real server.
const testSalt = "000102030405060708090a0b0c0d0e0f"

func TestMatches(t *testing.T) {
	h, err := HashAddress(testSalt, "192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	hosts := []host{{salt: testSalt, hash: h}}
	if !matches(hosts, []string{"198.51.100.7", "192.0.2.10"}) {
		t.Error("the allowed address did not match")
	}
	if matches(hosts, []string{"192.0.2.11", "203.0.113.5", "not an ip"}) {
		t.Error("another address matched")
	}
	// The IPv4-mapped IPv6 form is the same address.
	if !matches(hosts, []string{"::ffff:192.0.2.10"}) {
		t.Error("the IPv4-mapped form did not match")
	}
}

func TestAllowedHostsAreWellFormed(t *testing.T) {
	for _, h := range allowedHosts {
		if len(h.salt) != 32 || len(h.hash) != 2*kdfKeyLen {
			t.Errorf("malformed host entry %+v", h)
		}
	}
	if matches(allowedHosts, []string{"127.0.0.1", "192.0.2.10"}) {
		t.Error("a documentation address matched the demo server")
	}
}

func TestDemoUser(t *testing.T) {
	t.Cleanup(func() { Configure(false, "") })
	demoUser := &models.User{Username: "demo"}
	other := &models.User{Username: "alice"}

	Configure(false, "demo")
	if IsUser(demoUser) || Enabled() {
		t.Fatal("demo mode is on while disabled")
	}
	Configure(true, "Demo")
	if !Enabled() || !IsUser(demoUser) || IsUser(other) || !IsUsername(" DEMO ") {
		t.Fatal("the demo account is not recognised")
	}

	all := []string{"*"}
	if got := ServerPermissions(other, all); !slices.Equal(got, all) {
		t.Errorf("other users' permissions changed: %v", got)
	}
	got := ServerPermissions(demoUser, all)
	for _, p := range got {
		if p == "*" || p == "control.console" || p == "file.sftp" || p == "backup.download" {
			t.Errorf("demo account got %s", p)
		}
	}
	if !slices.Contains(got, "file.read") {
		t.Error("demo account cannot read files")
	}
	if got := ServerPermissions(demoUser, []string{"control.start", "file.read"}); !slices.Equal(got, []string{"file.read"}) {
		t.Errorf("subuser permissions were not narrowed: %v", got)
	}
	if got := ServerPermissions(demoUser, []string{}); len(got) != 0 {
		t.Errorf("a server the demo account cannot see became visible: %v", got)
	}
	if got := WebsocketPermissions(demoUser, all); !slices.Equal(got, []string{"websocket.connect"}) {
		t.Errorf("websocket permissions: %v", got)
	}
	for m, want := range map[string]bool{"GET": true, "HEAD": true, "OPTIONS": true, "POST": false, "PUT": false, "PATCH": false, "DELETE": false} {
		if ReadOnly(m) != want {
			t.Errorf("ReadOnly(%s) = %v", m, !want)
		}
	}
}
