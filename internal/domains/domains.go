// Package domains is the domain manager: administrators connect DNS zones
// through a DNS provider (Cloudflare) and edit their records from the
// panel, and server owners link subdomains of those zones to their
// servers. A server domain gets an A, AAAA or CNAME record that points at
// the server's allocation, and optionally an SRV record (such as
// _minecraft._tcp) so players can join without typing the port.
//
// Zones live in phoenix_dns_zones and server domains in
// phoenix_server_domains. Loop keeps the records in step when a server's
// address changes and removes the records of deleted servers.
package domains

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/settings"
)

// Setting keys.
const (
	KeyEnabled      = "phoenix:domains:enabled"
	KeyMaxPerServer = "phoenix:domains:max_per_server"
)

func init() {
	settings.RegisterDefaults(map[string]string{
		KeyEnabled:      "true",
		KeyMaxPerServer: "3",
	})
}

// SRVService is an SRV record a server domain can have.
type SRVService struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Label string `json:"label"` // "_minecraft._tcp"
}

// Services lists the SRV records server owners can add.
var Services = []SRVService{
	{ID: "minecraft", Name: "Minecraft: Java Edition", Label: "_minecraft._tcp"},
	{ID: "ts3", Name: "TeamSpeak 3", Label: "_ts3._udp"},
}

func service(id string) (SRVService, bool) {
	for _, s := range Services {
		if s.ID == id {
			return s, true
		}
	}
	return SRVService{}, false
}

// Reserved subdomains server owners cannot take.
var Reserved = []string{"www", "mail", "smtp", "imap", "pop", "pop3", "webmail", "ftp", "ns", "ns1", "ns2", "ns3", "ns4", "mx",
	"panel", "api", "admin", "autodiscover", "autoconfig", "cpanel", "status", "_dmarc", "_domainkey"}

// Zone is a row of phoenix_dns_zones.
type Zone struct {
	ID             uint32     `db:"id"`
	Domain         string     `db:"domain"`
	Provider       string     `db:"provider"`
	ProviderZoneID string     `db:"provider_zone_id"`
	Credential     string     `db:"credential"`
	AllowServers   bool       `db:"allow_servers"`
	CreatedAt      *time.Time `db:"created_at"`
	UpdatedAt      *time.Time `db:"updated_at"`
}

// Domain is a row of phoenix_server_domains.
type Domain struct {
	ID           uint32     `db:"id"`
	ServerID     uint32     `db:"server_id"`
	ZoneID       uint32     `db:"zone_id"`
	Subdomain    string     `db:"subdomain"`
	AllocationID *uint32    `db:"allocation_id"`
	SRVService   *string    `db:"srv_service"`
	RecordType   *string    `db:"record_type"`
	RecordID     *string    `db:"record_id"`
	RecordTarget *string    `db:"record_target"`
	SRVRecordID  *string    `db:"srv_record_id"`
	SRVPort      *uint32    `db:"srv_port"`
	LastError    *string    `db:"last_error"`
	SyncedAt     *time.Time `db:"synced_at"`
	CreatedAt    *time.Time `db:"created_at"`
	UpdatedAt    *time.Time `db:"updated_at"`
}

// FQDN is the domain's full name.
func (d *Domain) FQDN(z *Zone) string { return d.Subdomain + "." + z.Domain }

// Service manages zones and server domains.
type Service struct {
	DB       *sqlx.DB
	Enc      *laravel.Encrypter
	Settings *settings.Store
	Log      *slog.Logger
	// Provider builds a provider for a zone; nil uses NewProvider.
	Provider func(id, credential string) (Provider, error)
	// Interval is how often Loop checks the records; 0 is 5 minutes.
	Interval time.Duration
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) newProvider(id, credential string) (Provider, error) {
	if s.Provider != nil {
		return s.Provider(id, credential)
	}
	return NewProvider(id, credential, "", nil)
}

// ProviderFor returns the provider of a zone.
func (s *Service) ProviderFor(z *Zone) (Provider, error) {
	cred, err := s.Enc.DecryptString(z.Credential)
	if err != nil {
		return nil, errors.New("the zone's credential cannot be decrypted; enter it again")
	}
	return s.newProvider(z.Provider, cred)
}

// MaxPerServer is how many domains one server can have.
func (s *Service) MaxPerServer(ctx context.Context) int64 {
	return max(0, min(100, s.Settings.Int(ctx, KeyMaxPerServer, 3)))
}

// Enabled reports whether server owners can manage domains.
func (s *Service) Enabled(ctx context.Context) bool { return s.Settings.Bool(ctx, KeyEnabled) }

var (
	labelRe  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
)

// ValidSubdomain checks a server domain's label ("play").
func ValidSubdomain(label string) error {
	if !labelRe.MatchString(label) {
		return errors.New("may only contain lowercase letters, numbers and dashes, and cannot start or end with a dash")
	}
	if slices.Contains(Reserved, label) {
		return errors.New("is reserved")
	}
	return nil
}

// ValidDomain checks a zone's domain ("example.com").
func ValidDomain(domain string) bool { return len(domain) <= 191 && domainRe.MatchString(domain) }

// Target is where a server domain points.
type Target struct {
	Type  string // A, AAAA or CNAME
	Value string
	Port  uint32
	// Address is the address players use without the domain ("1.2.3.4:25565").
	Address string
}

// usableIP reports whether s is an IP a DNS record can point at; public
// reports whether it is reachable from the internet.
func usableIP(s string) (ip netip.Addr, ok, public bool) {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return netip.Addr{}, false, false
	}
	ip = ip.Unmap()
	return ip, true, !ip.IsPrivate()
}

func isHostname(s string) bool {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	return s != "" && s != "localhost" && domainRe.MatchString(s)
}

// ResolveTarget works out the record for an allocation on a node: its
// alias or IP when that is a public address, otherwise the node's FQDN (an
// A/AAAA record if it is an IP, a CNAME if it is a hostname). A private
// IP is used only when nothing public is known.
func ResolveTarget(ip string, alias *string, port uint32, nodeFQDN string) (Target, error) {
	cands := []string{}
	if alias != nil {
		cands = append(cands, *alias)
	}
	cands = append(cands, ip, nodeFQDN)
	addr := func(host string) string { return net.JoinHostPort(host, strconv.Itoa(int(port))) }
	ipTarget := func(a netip.Addr) Target {
		t := Target{Type: "A", Value: a.String(), Port: port, Address: addr(a.String())}
		if a.Is6() {
			t.Type = "AAAA"
		}
		return t
	}
	var private *netip.Addr
	for _, c := range cands {
		if a, ok, public := usableIP(c); ok {
			if public {
				return ipTarget(a), nil
			}
			if private == nil {
				private = &a
			}
		}
	}
	if isHostname(nodeFQDN) {
		host := strings.TrimSuffix(strings.ToLower(nodeFQDN), ".")
		return Target{Type: "CNAME", Value: host, Port: port, Address: addr(host)}, nil
	}
	if alias != nil && isHostname(*alias) {
		host := strings.TrimSuffix(strings.ToLower(*alias), ".")
		return Target{Type: "CNAME", Value: host, Port: port, Address: addr(host)}, nil
	}
	if private != nil {
		return ipTarget(*private), nil
	}
	return Target{}, errors.New("the server's allocation has no public IP and its node has no domain name to point at")
}

// ErrServerGone means a server domain's server was deleted.
var ErrServerGone = errors.New("the server no longer exists")

type allocRow struct {
	ID       uint32  `db:"id"`
	IP       string  `db:"ip"`
	IPAlias  *string `db:"ip_alias"`
	Port     uint32  `db:"port"`
	ServerID *uint32 `db:"server_id"`
	FQDN     string  `db:"fqdn"`
}

const allocQuery = `SELECT allocations.id, allocations.ip, allocations.ip_alias, allocations.port, allocations.server_id, nodes.fqdn
	FROM allocations JOIN nodes ON nodes.id = allocations.node_id WHERE allocations.id = ?`

// Desired works out where a server domain should point: its chosen
// allocation while that still belongs to the server, otherwise the
// server's primary allocation.
func (s *Service) Desired(ctx context.Context, d *Domain) (Target, error) {
	var primary uint32
	if err := s.DB.GetContext(ctx, &primary, "SELECT allocation_id FROM servers WHERE id = ?", d.ServerID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Target{}, ErrServerGone
		}
		return Target{}, err
	}
	var a allocRow
	found := false
	if d.AllocationID != nil {
		if err := s.DB.GetContext(ctx, &a, allocQuery, *d.AllocationID); err == nil && a.ServerID != nil && *a.ServerID == d.ServerID {
			found = true
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Target{}, err
		}
	}
	if !found {
		if err := s.DB.GetContext(ctx, &a, allocQuery, primary); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return Target{}, errors.New("the server has no allocation")
			}
			return Target{}, err
		}
	}
	return ResolveTarget(a.IP, a.IPAlias, a.Port, a.FQDN)
}

// UpToDate reports whether a domain's stored records match the target.
func UpToDate(d *Domain, t Target) bool {
	if d.RecordID == nil || d.RecordType == nil || d.RecordTarget == nil || *d.RecordType != t.Type || *d.RecordTarget != t.Value {
		return false
	}
	if d.SRVService != nil {
		return d.SRVRecordID != nil && d.SRVPort != nil && *d.SRVPort == t.Port
	}
	return d.SRVRecordID == nil
}

func ptr[T any](v T) *T { return &v }

// srvRecord is the SRV record of a domain, pointing at the domain itself
// (or straight at the CNAME target, since SRV targets must not be CNAMEs).
func srvRecord(d *Domain, z *Zone, t Target, svc SRVService) Record {
	target := d.FQDN(z)
	if t.Type == "CNAME" {
		target = t.Value
	}
	port := int(t.Port)
	return Record{Type: "SRV", Name: svc.Label + "." + d.FQDN(z), Content: target, TTL: 1, Priority: ptr(0), Weight: ptr(5), Port: &port}
}

// upsert creates a record, or updates it when id is set. A record that
// was deleted at the provider, or whose type changed, is made again.
func upsert(ctx context.Context, p Provider, zoneID string, id *string, oldType *string, rec Record) (string, error) {
	if id != nil && (oldType == nil || *oldType == rec.Type) {
		rec.ID = *id
		out, err := p.Update(ctx, zoneID, rec)
		if err == nil {
			return out.ID, nil
		}
		if !errors.Is(err, ErrRecordNotFound) {
			return "", err
		}
	} else if id != nil {
		if err := p.Delete(ctx, zoneID, *id); err != nil {
			return "", err
		}
	}
	out, err := p.Create(ctx, zoneID, rec)
	if err != nil {
		return "", err
	}
	return out.ID, nil
}

// Sync creates or updates a domain's records at the provider and saves
// the outcome on the row.
func (s *Service) Sync(ctx context.Context, d *Domain, z *Zone) error {
	err := s.sync(ctx, d, z)
	if err != nil {
		msg := err.Error()
		if len(msg) > 191 {
			msg = msg[:190] + "…"
		}
		d.LastError = &msg
	} else {
		d.LastError, d.SyncedAt = nil, ptr(s.now().UTC())
	}
	if _, dbErr := s.DB.ExecContext(ctx, `UPDATE phoenix_server_domains SET record_type = ?, record_id = ?, record_target = ?,
		srv_record_id = ?, srv_port = ?, last_error = ?, synced_at = ?, updated_at = ? WHERE id = ?`,
		d.RecordType, d.RecordID, d.RecordTarget, d.SRVRecordID, d.SRVPort, d.LastError, d.SyncedAt, s.now().UTC(), d.ID); dbErr != nil {
		return dbErr
	}
	return err
}

func (s *Service) sync(ctx context.Context, d *Domain, z *Zone) error {
	t, err := s.Desired(ctx, d)
	if err != nil {
		return err
	}
	p, err := s.ProviderFor(z)
	if err != nil {
		return err
	}
	id, err := upsert(ctx, p, z.ProviderZoneID, d.RecordID, d.RecordType, Record{Type: t.Type, Name: d.FQDN(z), Content: t.Value, TTL: 1})
	if err != nil {
		return err
	}
	d.RecordID, d.RecordType, d.RecordTarget = &id, ptr(t.Type), ptr(t.Value)
	if d.SRVService == nil {
		if d.SRVRecordID != nil {
			if err := p.Delete(ctx, z.ProviderZoneID, *d.SRVRecordID); err != nil {
				return err
			}
			d.SRVRecordID, d.SRVPort = nil, nil
		}
		return nil
	}
	svc, ok := service(*d.SRVService)
	if !ok {
		return fmt.Errorf("unknown SRV service %q", *d.SRVService)
	}
	srvID, err := upsert(ctx, p, z.ProviderZoneID, d.SRVRecordID, nil, srvRecord(d, z, t, svc))
	if err != nil {
		return err
	}
	d.SRVRecordID, d.SRVPort = &srvID, &t.Port
	return nil
}

// Remove deletes a domain's records at the provider and then the row.
func (s *Service) Remove(ctx context.Context, d *Domain, z *Zone) error {
	p, err := s.ProviderFor(z)
	if err != nil {
		return err
	}
	for _, id := range []*string{d.SRVRecordID, d.RecordID} {
		if id != nil {
			if err := p.Delete(ctx, z.ProviderZoneID, *id); err != nil {
				return err
			}
		}
	}
	_, err = s.DB.ExecContext(ctx, "DELETE FROM phoenix_server_domains WHERE id = ?", d.ID)
	return err
}

// Zone loads a zone.
func (s *Service) Zone(ctx context.Context, id uint32) (*Zone, error) {
	var z Zone
	if err := s.DB.GetContext(ctx, &z, "SELECT * FROM phoenix_dns_zones WHERE id = ?", id); err != nil {
		return nil, err
	}
	return &z, nil
}

// Check syncs every domain whose records are out of date and removes the
// domains of deleted servers.
func (s *Service) Check(ctx context.Context) {
	var list []Domain
	if err := s.DB.SelectContext(ctx, &list, "SELECT * FROM phoenix_server_domains ORDER BY id"); err != nil {
		s.Log.Warn("listing server domains failed", "error", err)
		return
	}
	zones := map[uint32]*Zone{}
	for i := range list {
		if ctx.Err() != nil {
			return
		}
		d := &list[i]
		z, ok := zones[d.ZoneID]
		if !ok {
			var err error
			if z, err = s.Zone(ctx, d.ZoneID); err != nil {
				s.Log.Warn("loading DNS zone failed", "zone", d.ZoneID, "error", err)
				continue
			}
			zones[d.ZoneID] = z
		}
		t, err := s.Desired(ctx, d)
		switch {
		case errors.Is(err, ErrServerGone):
			if err := s.Remove(ctx, d, z); err != nil {
				s.Log.Warn("removing the DNS records of a deleted server failed", "domain", d.FQDN(z), "error", err)
			}
		case err != nil:
			// Sync records the reason on the row.
			_ = s.Sync(ctx, d, z)
		case !UpToDate(d, t) || d.LastError != nil:
			if err := s.Sync(ctx, d, z); err != nil {
				s.Log.Warn("updating DNS records failed", "domain", d.FQDN(z), "error", err)
			}
		}
	}
}

// Loop runs Check on an interval until ctx ends.
func (s *Service) Loop(ctx context.Context) {
	every := s.Interval
	if every <= 0 {
		every = 5 * time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Check(ctx)
		}
	}
}
