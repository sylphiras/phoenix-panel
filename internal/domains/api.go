package domains

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/sylphiras/phoenix-panel/internal/api"
)

// ZoneView is a zone as the admin API shows it; the credential is never
// sent back.
type ZoneView struct {
	ID             uint32     `json:"id"`
	Domain         string     `json:"domain"`
	Provider       string     `json:"provider"`
	ProviderZoneID string     `json:"provider_zone_id"`
	AllowServers   bool       `json:"allow_servers"`
	DomainsCount   int        `json:"domains_count"`
	CreatedAt      *time.Time `json:"created_at"`
}

// DomainView is a server domain as the API shows it.
type DomainView struct {
	ID               uint32     `json:"id"`
	Name             string     `json:"name"`
	Subdomain        string     `json:"subdomain"`
	ZoneID           uint32     `json:"zone_id"`
	Zone             string     `json:"zone"`
	AllocationID     *uint32    `json:"allocation_id"`
	Address          string     `json:"address"`
	RecordType       *string    `json:"record_type"`
	Target           *string    `json:"target"`
	SRVService       *string    `json:"srv_service"`
	SRVPort          *uint32    `json:"srv_port"`
	Status           string     `json:"status"`
	LastError        *string    `json:"last_error"`
	SyncedAt         *time.Time `json:"synced_at"`
	CreatedAt        *time.Time `json:"created_at"`
	ServerID         uint32     `json:"server_id"`
	ServerName       *string    `json:"server_name,omitempty"`
	ServerIdentifier *string    `json:"server_identifier,omitempty"`
}

type domainRow struct {
	Domain
	ZoneDomain       string  `db:"zone_domain"`
	ServerName       *string `db:"server_name"`
	ServerIdentifier *string `db:"server_identifier"`
}

const domainSelect = `SELECT d.*, z.domain AS zone_domain, s.name AS server_name, s.uuidShort AS server_identifier
	FROM phoenix_server_domains d JOIN phoenix_dns_zones z ON z.id = d.zone_id LEFT JOIN servers s ON s.id = d.server_id`

func (s *Service) domainViews(ctx context.Context, where string, args ...any) ([]DomainView, error) {
	var rows []domainRow
	if err := s.DB.SelectContext(ctx, &rows, domainSelect+" "+where+" ORDER BY d.id", args...); err != nil {
		return nil, err
	}
	out := make([]DomainView, 0, len(rows))
	for i := range rows {
		d := &rows[i]
		v := DomainView{ID: d.ID, Name: d.Subdomain + "." + d.ZoneDomain, Subdomain: d.Subdomain, ZoneID: d.ZoneID, Zone: d.ZoneDomain,
			AllocationID: d.AllocationID, RecordType: d.RecordType, Target: d.RecordTarget, SRVService: d.SRVService, SRVPort: d.SRVPort,
			LastError: d.LastError, SyncedAt: d.SyncedAt, CreatedAt: d.CreatedAt, ServerID: d.ServerID,
			ServerName: d.ServerName, ServerIdentifier: d.ServerIdentifier}
		t, err := s.Desired(ctx, &d.Domain)
		switch {
		case err != nil:
			v.Status = "error"
			if v.LastError == nil {
				msg := err.Error()
				v.LastError = &msg
			}
		case d.LastError != nil:
			v.Status, v.Address = "error", t.Address
		case !UpToDate(&d.Domain, t):
			v.Status, v.Address = "pending", t.Address
		default:
			v.Status, v.Address = "active", t.Address
		}
		out = append(out, v)
	}
	return out, nil
}

func fieldError(field, detail string) error {
	return api.MergeValidation(nil, []api.ErrorObject{{Code: "ValidationException", Status: "422", Detail: detail,
		Meta: api.ValidationMeta{SourceField: field, Rule: "invalid"}}})
}

func providerError(err error) error {
	return api.Display("DisplayException", err.Error())
}

func paramID(r *http.Request, name string) (uint32, error) {
	id, err := strconv.ParseUint(chi.URLParam(r, name), 10, 32)
	if err != nil {
		return 0, api.ErrNotFound
	}
	return uint32(id), nil
}

func (s *Service) zoneParam(r *http.Request) (*Zone, error) {
	id, err := paramID(r, "zone")
	if err != nil {
		return nil, err
	}
	z, err := s.Zone(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, api.ErrNotFound
	}
	return z, err
}

func writeData(w http.ResponseWriter, v any) {
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": v})
}

// ---------------------------------------------------------------------
// Admin API: /api/phoenix/admin/domains

// AdminRoutes registers the admin endpoints. The caller requires a root
// admin.
func (s *Service) AdminRoutes(r chi.Router) {
	w := func(f api.HandlerFunc) http.HandlerFunc { return api.Wrap(s.Log, f) }
	r.Get("/", w(s.adminOverview))
	r.Post("/zones", w(s.storeZone))
	r.Patch("/zones/{zone}", w(s.updateZone))
	r.Delete("/zones/{zone}", w(s.deleteZone))
	r.Get("/zones/{zone}/records", w(s.listRecords))
	r.Post("/zones/{zone}/records", w(s.storeRecord))
	r.Put("/zones/{zone}/records/{record}", w(s.updateRecord))
	r.Delete("/zones/{zone}/records/{record}", w(s.deleteRecord))
	r.Post("/server-domains/{domain}/sync", w(s.adminSyncDomain))
	r.Delete("/server-domains/{domain}", w(s.adminDeleteDomain))
}

func (s *Service) zoneViews(ctx context.Context) ([]ZoneView, error) {
	var rows []struct {
		Zone
		Count int `db:"domains_count"`
	}
	if err := s.DB.SelectContext(ctx, &rows, `SELECT z.*, (SELECT COUNT(*) FROM phoenix_server_domains d WHERE d.zone_id = z.id) AS domains_count
		FROM phoenix_dns_zones z ORDER BY z.domain`); err != nil {
		return nil, err
	}
	out := make([]ZoneView, 0, len(rows))
	for _, z := range rows {
		out = append(out, ZoneView{ID: z.ID, Domain: z.Domain, Provider: z.Provider, ProviderZoneID: z.ProviderZoneID,
			AllowServers: z.AllowServers, DomainsCount: z.Count, CreatedAt: z.CreatedAt})
	}
	return out, nil
}

func (s *Service) adminOverview(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	zones, err := s.zoneViews(ctx)
	if err != nil {
		return err
	}
	domains, err := s.domainViews(ctx, "")
	if err != nil {
		return err
	}
	writeData(w, map[string]any{"zones": zones, "domains": domains, "providers": Providers, "record_types": RecordTypes,
		"services": Services, "enabled": s.Enabled(ctx), "max_per_server": s.MaxPerServer(ctx)})
	return nil
}

func (s *Service) storeZone(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	ids := []string{}
	for _, p := range Providers {
		ids = append(ids, p.ID)
	}
	if err := (&api.Validator{DB: s.DB}).Validate(ctx, in, api.Rules{
		{Field: "domain", Rules: "required|string|max:191"},
		{Field: "provider", Rules: "required|string|in:" + strings.Join(ids, ",")},
		{Field: "credential", Rules: "required|string|max:500"},
		{Field: "allow_servers", Rules: "sometimes|boolean"},
	}); err != nil {
		return err
	}
	domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.String("domain"))), ".")
	if !ValidDomain(domain) {
		return fieldError("domain", "The domain must be a domain name such as example.com.")
	}
	var exists int
	if err := s.DB.GetContext(ctx, &exists, "SELECT COUNT(*) FROM phoenix_dns_zones WHERE domain = ?", domain); err != nil {
		return err
	}
	if exists > 0 {
		return fieldError("domain", "This domain has already been added.")
	}
	cred := strings.TrimSpace(in.String("credential"))
	p, err := s.newProvider(in.String("provider"), cred)
	if err != nil {
		return err
	}
	zoneID, err := p.Zone(ctx, domain)
	if err != nil {
		return providerError(err)
	}
	enc, err := s.Enc.EncryptString(cred)
	if err != nil {
		return err
	}
	allow := true
	if in.Has("allow_servers") {
		allow = in.Bool("allow_servers")
	}
	now := s.now().UTC()
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO phoenix_dns_zones (domain, provider, provider_zone_id, credential, allow_servers, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, domain, in.String("provider"), zoneID, enc, allow, now, now); err != nil {
		return err
	}
	zones, err := s.zoneViews(ctx)
	if err != nil {
		return err
	}
	writeData(w, zones)
	return nil
}

func (s *Service) updateZone(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	z, err := s.zoneParam(r)
	if err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := (&api.Validator{DB: s.DB}).Validate(ctx, in, api.Rules{
		{Field: "credential", Rules: "sometimes|nullable|string|max:500"},
		{Field: "allow_servers", Rules: "sometimes|boolean"},
	}); err != nil {
		return err
	}
	if in.Has("allow_servers") {
		z.AllowServers = in.Bool("allow_servers")
	}
	// An empty credential keeps the stored one.
	if cred := strings.TrimSpace(in.String("credential")); cred != "" {
		p, err := s.newProvider(z.Provider, cred)
		if err != nil {
			return err
		}
		zoneID, err := p.Zone(ctx, z.Domain)
		if err != nil {
			return providerError(err)
		}
		if z.Credential, err = s.Enc.EncryptString(cred); err != nil {
			return err
		}
		z.ProviderZoneID = zoneID
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE phoenix_dns_zones SET provider_zone_id = ?, credential = ?, allow_servers = ?, updated_at = ? WHERE id = ?`,
		z.ProviderZoneID, z.Credential, z.AllowServers, s.now().UTC(), z.ID); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

func (s *Service) deleteZone(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	z, err := s.zoneParam(r)
	if err != nil {
		return err
	}
	var n int
	if err := s.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM phoenix_server_domains WHERE zone_id = ?", z.ID); err != nil {
		return err
	}
	if n > 0 {
		return api.Display("DisplayException", "Servers still use "+strconv.Itoa(n)+" subdomains of "+z.Domain+". Remove them first.")
	}
	if _, err := s.DB.ExecContext(ctx, "DELETE FROM phoenix_dns_zones WHERE id = ?", z.ID); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

// RecordView is a provider record with the server domain that manages it.
type RecordView struct {
	Record
	ManagedBy *DomainView `json:"managed_by"`
}

func (s *Service) managed(ctx context.Context, zoneID uint32) (map[string]*DomainView, error) {
	views, err := s.domainViews(ctx, "WHERE d.zone_id = ?", zoneID)
	if err != nil {
		return nil, err
	}
	var rows []Domain
	if err := s.DB.SelectContext(ctx, &rows, "SELECT * FROM phoenix_server_domains WHERE zone_id = ?", zoneID); err != nil {
		return nil, err
	}
	byID := map[uint32]*DomainView{}
	for i := range views {
		byID[views[i].ID] = &views[i]
	}
	out := map[string]*DomainView{}
	for _, d := range rows {
		for _, id := range []*string{d.RecordID, d.SRVRecordID} {
			if id != nil {
				out[*id] = byID[d.ID]
			}
		}
	}
	return out, nil
}

func (s *Service) listRecords(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	z, err := s.zoneParam(r)
	if err != nil {
		return err
	}
	p, err := s.ProviderFor(z)
	if err != nil {
		return providerError(err)
	}
	recs, err := p.List(ctx, z.ProviderZoneID)
	if err != nil {
		return providerError(err)
	}
	managed, err := s.managed(ctx, z.ID)
	if err != nil {
		return err
	}
	out := make([]RecordView, 0, len(recs))
	for _, rec := range recs {
		out = append(out, RecordView{Record: rec, ManagedBy: managed[rec.ID]})
	}
	slices.SortStableFunc(out, func(a, b RecordView) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Type, b.Type)
	})
	writeData(w, map[string]any{"zone": ZoneView{ID: z.ID, Domain: z.Domain, Provider: z.Provider, ProviderZoneID: z.ProviderZoneID,
		AllowServers: z.AllowServers, CreatedAt: z.CreatedAt}, "records": out})
	return nil
}

// readRecord validates a record from the record editor. Name may be "@",
// a name relative to the zone or the full name.
func readRecord(r *http.Request, z *Zone, v *api.Validator) (Record, error) {
	in, err := api.ReadInput(r)
	if err != nil {
		return Record{}, err
	}
	if err := v.Validate(r.Context(), in, api.Rules{
		{Field: "type", Rules: "required|string|in:" + strings.Join(RecordTypes, ",")},
		{Field: "name", Rules: "required|string|max:191"},
		{Field: "content", Rules: "required|string|max:2048"},
		{Field: "ttl", Rules: "sometimes|nullable|integer|between:1,86400"},
		{Field: "proxied", Rules: "sometimes|boolean"},
		{Field: "priority", Rules: "sometimes|nullable|integer|between:0,65535"},
		{Field: "weight", Rules: "sometimes|nullable|integer|between:0,65535"},
		{Field: "port", Rules: "sometimes|nullable|integer|between:0,65535"},
	}); err != nil {
		return Record{}, err
	}
	rec := Record{Type: in.String("type"), Content: strings.TrimSpace(in.String("content")), TTL: 1, Proxied: in.Bool("proxied")}
	if t := in.IntPtr("ttl"); t != nil {
		rec.TTL = int(*t)
		if rec.TTL != 1 && rec.TTL < 60 {
			return Record{}, fieldError("ttl", "The TTL must be 1 (automatic) or at least 60 seconds.")
		}
	}
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.String("name"))), ".")
	switch {
	case name == "@" || name == z.Domain:
		name = z.Domain
	case strings.HasSuffix(name, "."+z.Domain):
	default:
		name += "." + z.Domain
	}
	rel := strings.TrimSuffix(strings.TrimSuffix(name, z.Domain), ".")
	for _, l := range strings.Split(rel, ".") {
		if rel != "" && (l == "" || len(l) > 63 || strings.Trim(l, "abcdefghijklmnopqrstuvwxyz0123456789-_*") != "") {
			return Record{}, fieldError("name", "The name is not a valid DNS name.")
		}
	}
	rec.Name = name
	intp := func(k string) *int {
		if p := in.IntPtr(k); p != nil {
			v := int(*p)
			return &v
		}
		return nil
	}
	switch rec.Type {
	case "A", "AAAA":
		ip, err := netip.ParseAddr(rec.Content)
		if err != nil || ip.Is4() != (rec.Type == "A") {
			return Record{}, fieldError("content", "The content must be an IPv"+map[bool]string{true: "4", false: "6"}[rec.Type == "A"]+" address.")
		}
	case "CNAME":
		if !isHostname(rec.Content) {
			return Record{}, fieldError("content", "The target must be a host name.")
		}
	case "MX":
		if !isHostname(rec.Content) {
			return Record{}, fieldError("content", "The mail server must be a host name.")
		}
		if rec.Priority = intp("priority"); rec.Priority == nil {
			rec.Priority = ptr(10)
		}
	case "SRV":
		if !isHostname(rec.Content) {
			return Record{}, fieldError("content", "The target must be a host name.")
		}
		if !strings.HasPrefix(name, "_") {
			return Record{}, fieldError("name", "An SRV record's name starts with the service, such as _minecraft._tcp.")
		}
		rec.Priority, rec.Weight, rec.Port = intp("priority"), intp("weight"), intp("port")
		if rec.Port == nil {
			return Record{}, fieldError("port", "The port is required for SRV records.")
		}
		if rec.Priority == nil {
			rec.Priority = ptr(0)
		}
		if rec.Weight == nil {
			rec.Weight = ptr(5)
		}
	}
	if rec.Type != "A" && rec.Type != "AAAA" && rec.Type != "CNAME" {
		rec.Proxied = false
	}
	return rec, nil
}

func (s *Service) refuseManaged(ctx context.Context, z *Zone, recordID string) error {
	m, err := s.managed(ctx, z.ID)
	if err != nil {
		return err
	}
	if d := m[recordID]; d != nil {
		return api.Display("DisplayException", "This record belongs to the server domain "+d.Name+". Change or remove it from the server domains list.")
	}
	return nil
}

func (s *Service) storeRecord(w http.ResponseWriter, r *http.Request) error {
	z, err := s.zoneParam(r)
	if err != nil {
		return err
	}
	rec, err := readRecord(r, z, &api.Validator{DB: s.DB})
	if err != nil {
		return err
	}
	p, err := s.ProviderFor(z)
	if err != nil {
		return providerError(err)
	}
	out, err := p.Create(r.Context(), z.ProviderZoneID, rec)
	if err != nil {
		return providerError(err)
	}
	writeData(w, out)
	return nil
}

func (s *Service) updateRecord(w http.ResponseWriter, r *http.Request) error {
	z, err := s.zoneParam(r)
	if err != nil {
		return err
	}
	id := chi.URLParam(r, "record")
	if err := s.refuseManaged(r.Context(), z, id); err != nil {
		return err
	}
	rec, err := readRecord(r, z, &api.Validator{DB: s.DB})
	if err != nil {
		return err
	}
	rec.ID = id
	p, err := s.ProviderFor(z)
	if err != nil {
		return providerError(err)
	}
	out, err := p.Update(r.Context(), z.ProviderZoneID, rec)
	if errors.Is(err, ErrRecordNotFound) {
		return api.ErrNotFound
	}
	if err != nil {
		return providerError(err)
	}
	writeData(w, out)
	return nil
}

func (s *Service) deleteRecord(w http.ResponseWriter, r *http.Request) error {
	z, err := s.zoneParam(r)
	if err != nil {
		return err
	}
	id := chi.URLParam(r, "record")
	if err := s.refuseManaged(r.Context(), z, id); err != nil {
		return err
	}
	p, err := s.ProviderFor(z)
	if err != nil {
		return providerError(err)
	}
	if err := p.Delete(r.Context(), z.ProviderZoneID, id); err != nil {
		return providerError(err)
	}
	api.NoContent(w)
	return nil
}

func (s *Service) loadDomain(ctx context.Context, id uint32, serverID *uint32) (*Domain, *Zone, error) {
	q, args := "SELECT * FROM phoenix_server_domains WHERE id = ?", []any{id}
	if serverID != nil {
		q, args = q+" AND server_id = ?", append(args, *serverID)
	}
	var d Domain
	if err := s.DB.GetContext(ctx, &d, q, args...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, api.ErrNotFound
		}
		return nil, nil, err
	}
	z, err := s.Zone(ctx, d.ZoneID)
	if err != nil {
		return nil, nil, err
	}
	return &d, z, nil
}

func (s *Service) syncResponse(w http.ResponseWriter, r *http.Request, d *Domain, z *Zone) error {
	if err := s.Sync(r.Context(), d, z); err != nil {
		if errors.Is(err, ErrServerGone) {
			return api.ErrNotFound
		}
		return providerError(err)
	}
	views, err := s.domainViews(r.Context(), "WHERE d.id = ?", d.ID)
	if err != nil || len(views) == 0 {
		return err
	}
	writeData(w, views[0])
	return nil
}

func (s *Service) adminSyncDomain(w http.ResponseWriter, r *http.Request) error {
	id, err := paramID(r, "domain")
	if err != nil {
		return err
	}
	d, z, err := s.loadDomain(r.Context(), id, nil)
	if err != nil {
		return err
	}
	return s.syncResponse(w, r, d, z)
}

func (s *Service) adminDeleteDomain(w http.ResponseWriter, r *http.Request) error {
	id, err := paramID(r, "domain")
	if err != nil {
		return err
	}
	d, z, err := s.loadDomain(r.Context(), id, nil)
	if err != nil {
		return err
	}
	if err := s.Remove(r.Context(), d, z); err != nil {
		return providerError(err)
	}
	api.NoContent(w)
	return nil
}

// ---------------------------------------------------------------------
// Client API: /api/client/servers/{server}/domains

// Access is what a request may do with a server's domains.
type Access struct {
	ServerID uint32
	// Write allows adding, syncing and removing domains.
	Write bool
	// Admin skips the panel's limits and may use every zone.
	Admin bool
}

// Scope resolves the server of a request and what the user may do. It
// returns an error to refuse the request.
type Scope func(r *http.Request) (Access, error)

// OnChange is called after a domain is added or removed, for the
// activity log. event is "create" or "delete".
type OnChange func(r *http.Request, event, name string)

// ServerRoutes registers GET /, POST /, POST /{domain}/sync and
// DELETE /{domain} for one server.
func (s *Service) ServerRoutes(r chi.Router, scope Scope, onChange OnChange) {
	w := func(write bool, f func(http.ResponseWriter, *http.Request, Access) error) http.HandlerFunc {
		return api.Wrap(s.Log, func(w http.ResponseWriter, r *http.Request) error {
			a, err := scope(r)
			if err != nil {
				return err
			}
			if !a.Admin && !s.Enabled(r.Context()) {
				return api.Forbidden("The domain manager is turned off on this panel.")
			}
			if write && !a.Write {
				return api.Forbidden("This action is unauthorized.")
			}
			return f(w, r, a)
		})
	}
	if onChange == nil {
		onChange = func(*http.Request, string, string) {}
	}
	r.Get("/", w(false, s.serverList))
	r.Post("/", w(true, func(w http.ResponseWriter, r *http.Request, a Access) error { return s.serverStore(w, r, a, onChange) }))
	r.Post("/{domain}/sync", w(true, s.serverSync))
	r.Delete("/{domain}", w(true, func(w http.ResponseWriter, r *http.Request, a Access) error { return s.serverDelete(w, r, a, onChange) }))
}

type zoneOption struct {
	ID     uint32 `db:"id" json:"id"`
	Domain string `db:"domain" json:"domain"`
}

func (s *Service) zoneOptions(ctx context.Context, admin bool) ([]zoneOption, error) {
	q := "SELECT id, domain FROM phoenix_dns_zones"
	if !admin {
		q += " WHERE allow_servers = 1"
	}
	out := []zoneOption{}
	return out, s.DB.SelectContext(ctx, &out, q+" ORDER BY domain")
}

func (s *Service) serverList(w http.ResponseWriter, r *http.Request, a Access) error {
	ctx := r.Context()
	domains, err := s.domainViews(ctx, "WHERE d.server_id = ?", a.ServerID)
	if err != nil {
		return err
	}
	for i := range domains {
		domains[i].ServerName, domains[i].ServerIdentifier = nil, nil
	}
	zones, err := s.zoneOptions(ctx, a.Admin)
	if err != nil {
		return err
	}
	var primary uint32
	if err := s.DB.GetContext(ctx, &primary, "SELECT allocation_id FROM servers WHERE id = ?", a.ServerID); err != nil {
		return err
	}
	type alloc struct {
		ID      uint32  `db:"id" json:"id"`
		IP      string  `db:"ip" json:"ip"`
		Alias   *string `db:"ip_alias" json:"alias"`
		Port    uint32  `db:"port" json:"port"`
		Primary bool    `db:"-" json:"primary"`
	}
	allocs := []alloc{}
	if err := s.DB.SelectContext(ctx, &allocs, "SELECT id, ip, ip_alias, port FROM allocations WHERE server_id = ? ORDER BY ip, port", a.ServerID); err != nil {
		return err
	}
	for i := range allocs {
		allocs[i].Primary = allocs[i].ID == primary
	}
	max := s.MaxPerServer(ctx)
	if a.Admin {
		max = 100
	}
	writeData(w, map[string]any{"domains": domains, "zones": zones, "allocations": allocs, "services": Services,
		"max_domains": max, "can_write": a.Write, "reserved": Reserved})
	return nil
}

func (s *Service) serverStore(w http.ResponseWriter, r *http.Request, a Access, onChange OnChange) error {
	ctx := r.Context()
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	svcIDs := []string{}
	for _, x := range Services {
		svcIDs = append(svcIDs, x.ID)
	}
	if err := (&api.Validator{DB: s.DB}).Validate(ctx, in, api.Rules{
		{Field: "zone_id", Rules: "required|integer"},
		{Field: "subdomain", Rules: "required|string|max:63"},
		{Field: "allocation_id", Rules: "sometimes|nullable|integer"},
		{Field: "srv_service", Rules: "sometimes|nullable|string|in:" + strings.Join(svcIDs, ",")},
	}); err != nil {
		return err
	}
	sub := strings.ToLower(strings.TrimSpace(in.String("subdomain")))
	if err := ValidSubdomain(sub); err != nil {
		return fieldError("subdomain", "The subdomain "+err.Error()+".")
	}
	z, err := s.Zone(ctx, uint32(in.Int("zone_id")))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !z.AllowServers && !a.Admin) {
		return fieldError("zone_id", "The selected domain is not available.")
	}
	if err != nil {
		return err
	}
	var count int
	if err := s.DB.GetContext(ctx, &count, "SELECT COUNT(*) FROM phoenix_server_domains WHERE server_id = ?", a.ServerID); err != nil {
		return err
	}
	if !a.Admin && int64(count) >= s.MaxPerServer(ctx) {
		return api.Display("DisplayException", "This server already has the most domains it can have ("+strconv.FormatInt(s.MaxPerServer(ctx), 10)+").")
	}
	var taken int
	if err := s.DB.GetContext(ctx, &taken, "SELECT COUNT(*) FROM phoenix_server_domains WHERE zone_id = ? AND subdomain = ?", z.ID, sub); err != nil {
		return err
	}
	if taken > 0 {
		return fieldError("subdomain", sub+"."+z.Domain+" is already taken.")
	}
	var allocID *uint32
	if id := in.IntPtr("allocation_id"); id != nil && *id > 0 {
		var owner *uint32
		if err := s.DB.GetContext(ctx, &owner, "SELECT server_id FROM allocations WHERE id = ?", *id); err != nil || owner == nil || *owner != a.ServerID {
			return fieldError("allocation_id", "The selected allocation does not belong to this server.")
		}
		allocID = ptr(uint32(*id))
	}
	var srv *string
	if v := in.String("srv_service"); v != "" {
		srv = &v
	}
	p, err := s.ProviderFor(z)
	if err != nil {
		return providerError(err)
	}
	// Don't take over a name someone already uses at the provider.
	fqdn := sub + "." + z.Domain
	recs, err := p.List(ctx, z.ProviderZoneID)
	if err != nil {
		return providerError(err)
	}
	for _, rec := range recs {
		if strings.EqualFold(rec.Name, fqdn) || strings.HasSuffix(strings.ToLower(rec.Name), "."+fqdn) {
			return fieldError("subdomain", fqdn+" is already in use.")
		}
	}
	now := s.now().UTC()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO phoenix_server_domains (server_id, zone_id, subdomain, allocation_id, srv_service, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, a.ServerID, z.ID, sub, allocID, srv, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	d, _, err := s.loadDomain(ctx, uint32(id), &a.ServerID)
	if err != nil {
		return err
	}
	if err := s.Sync(ctx, d, z); err != nil {
		// Undo: a domain that never worked is not kept.
		if rmErr := s.Remove(context.WithoutCancel(ctx), d, z); rmErr != nil {
			s.Log.Warn("removing a failed server domain failed", "domain", fqdn, "error", rmErr)
		}
		return providerError(err)
	}
	onChange(r, "create", fqdn)
	views, err := s.domainViews(ctx, "WHERE d.id = ?", d.ID)
	if err != nil || len(views) == 0 {
		return err
	}
	views[0].ServerName, views[0].ServerIdentifier = nil, nil
	writeData(w, views[0])
	return nil
}

func (s *Service) serverSync(w http.ResponseWriter, r *http.Request, a Access) error {
	id, err := paramID(r, "domain")
	if err != nil {
		return err
	}
	d, z, err := s.loadDomain(r.Context(), id, &a.ServerID)
	if err != nil {
		return err
	}
	return s.syncResponse(w, r, d, z)
}

func (s *Service) serverDelete(w http.ResponseWriter, r *http.Request, a Access, onChange OnChange) error {
	id, err := paramID(r, "domain")
	if err != nil {
		return err
	}
	d, z, err := s.loadDomain(r.Context(), id, &a.ServerID)
	if err != nil {
		return err
	}
	if err := s.Remove(r.Context(), d, z); err != nil {
		return providerError(err)
	}
	onChange(r, "delete", d.FQDN(z))
	api.NoContent(w)
	return nil
}
