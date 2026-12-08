package application

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
)

// tctx carries what transformers need: the database, the principal (for
// include permissions) and the requested includes.
type tctx struct {
	ctx context.Context
	h   *Handler
	p   *auth.Principal
}

func (h *Handler) tc(r *http.Request) *tctx {
	return &tctx{ctx: r.Context(), h: h, p: auth.FromContext(r.Context())}
}

func (t *tctx) can(resource string) bool { return t.p != nil && t.p.CanInclude(resource) }

// ---- Users ----

type userAttrs struct {
	ID         uint32  `json:"id"`
	ExternalID *string `json:"external_id"`
	UUID       string  `json:"uuid"`
	Username   string  `json:"username"`
	Email      string  `json:"email"`
	FirstName  *string `json:"first_name"`
	LastName   *string `json:"last_name"`
	Language   string  `json:"language"`
	RootAdmin  bool    `json:"root_admin"`
	TwoFactor  bool    `json:"2fa"`
	CreatedAt  *string `json:"created_at"`
	UpdatedAt  *string `json:"updated_at"`
}

func (t *tctx) user(u *models.User, inc api.Includes) (api.Item, error) {
	it := api.NewItem("user", userAttrs{
		ID: u.ID, ExternalID: u.ExternalID, UUID: u.UUID, Username: u.Username, Email: u.Email,
		FirstName: u.NameFirst, LastName: u.NameLast, Language: u.Language, RootAdmin: u.RootAdmin,
		TwoFactor: u.UseTotp, CreatedAt: api.Atom(u.CreatedAt), UpdatedAt: api.Atom(u.UpdatedAt),
	})
	if inc.Has("servers") {
		if !t.can(auth.ResourceServers) {
			it.With("servers", api.Null{})
		} else {
			var servers []models.Server
			if err := t.h.DB.SelectContext(t.ctx, &servers, "SELECT * FROM servers WHERE owner_id = ?", u.ID); err != nil {
				return it, err
			}
			l, err := t.serverList(servers, inc.Sub("servers"))
			if err != nil {
				return it, err
			}
			it.With("servers", l)
		}
	}
	return it, nil
}

// ---- Locations ----

type locationAttrs struct {
	ID        uint32  `json:"id"`
	Short     string  `json:"short"`
	Long      *string `json:"long"`
	UpdatedAt *string `json:"updated_at"`
	CreatedAt *string `json:"created_at"`
}

func (t *tctx) location(l *models.Location, inc api.Includes) (api.Item, error) {
	it := api.NewItem("location", locationAttrs{l.ID, l.Short, l.Long, api.Atom(l.UpdatedAt), api.Atom(l.CreatedAt)})
	for _, name := range []string{"nodes", "servers"} {
		if !inc.Has(name) {
			continue
		}
		switch name {
		case "nodes":
			if !t.can(auth.ResourceNodes) {
				it.With("nodes", api.Null{})
				continue
			}
			var nodes []models.Node
			if err := t.h.DB.SelectContext(t.ctx, &nodes, "SELECT * FROM nodes WHERE location_id = ?", l.ID); err != nil {
				return it, err
			}
			list := api.List{}
			for i := range nodes {
				n, err := t.node(&nodes[i], inc.Sub("nodes"))
				if err != nil {
					return it, err
				}
				list.Data = append(list.Data, n)
			}
			it.With("nodes", list)
		case "servers":
			if !t.can(auth.ResourceServers) {
				it.With("servers", api.Null{})
				continue
			}
			var servers []models.Server
			if err := t.h.DB.SelectContext(t.ctx, &servers, "SELECT servers.* FROM servers INNER JOIN nodes ON nodes.id = servers.node_id WHERE nodes.location_id = ?", l.ID); err != nil {
				return it, err
			}
			list, err := t.serverList(servers, inc.Sub("servers"))
			if err != nil {
				return it, err
			}
			it.With("servers", list)
		}
	}
	return it, nil
}

// ---- Nodes ----

type allocatedResources struct {
	Memory int64 `json:"memory"`
	Disk   int64 `json:"disk"`
}

type nodeAttrs struct {
	ID                 uint32  `json:"id"`
	UUID               string  `json:"uuid"`
	Public             bool    `json:"public"`
	Name               string  `json:"name"`
	Description        *string `json:"description"`
	LocationID         uint32  `json:"location_id"`
	FQDN               string  `json:"fqdn"`
	Scheme             string  `json:"scheme"`
	BehindProxy        bool    `json:"behind_proxy"`
	MaintenanceMode    bool    `json:"maintenance_mode"`
	Memory             uint32  `json:"memory"`
	MemoryOverallocate int32   `json:"memory_overallocate"`
	Disk               uint32  `json:"disk"`
	DiskOverallocate   int32   `json:"disk_overallocate"`
	UploadSize         uint32  `json:"upload_size"`
	DaemonListen       uint16  `json:"daemon_listen"`
	DaemonSFTP         uint16  `json:"daemon_sftp"`
	DaemonBase         string  `json:"daemon_base"`
	CreatedAt          *string `json:"created_at"`
	UpdatedAt          *string `json:"updated_at"`
	// SumMemory and SumDisk are the extra columns FindViableNodesService
	// selects; MySQL returns the DECIMAL sums as strings.
	SumMemory *string `json:"sum_memory,omitempty"`
	SumDisk   *string `json:"sum_disk,omitempty"`
	// Mounts appears only after an update, where Pterodactyl has loaded the
	// relation while building the Wings configuration.
	Mounts             *[]*orderedmap.Map `json:"mounts,omitempty"`
	AllocatedResources allocatedResources `json:"allocated_resources"`
}

func (t *tctx) node(n *models.Node, inc api.Includes) (api.Item, error) {
	return t.nodeWithSums(n, inc, nil)
}

// nodeWithSums is node with the sum_memory and sum_disk columns of a
// deployable node query.
func (t *tctx) nodeWithSums(n *models.Node, inc api.Includes, sums *[2]string) (api.Item, error) {
	var res allocatedResources
	if err := t.h.DB.GetContext(t.ctx, &res, "SELECT CAST(COALESCE(SUM(memory),0) AS SIGNED) AS memory, CAST(COALESCE(SUM(disk),0) AS SIGNED) AS disk FROM servers WHERE node_id = ?", n.ID); err != nil {
		return api.Item{}, err
	}
	attrs := nodeAttrs{
		ID: n.ID, UUID: n.UUID, Public: n.Public, Name: n.Name, Description: n.Description, LocationID: n.LocationID,
		FQDN: n.FQDN, Scheme: n.Scheme, BehindProxy: n.BehindProxy, MaintenanceMode: n.MaintenanceMode,
		Memory: n.Memory, MemoryOverallocate: n.MemoryOverallocate, Disk: n.Disk, DiskOverallocate: n.DiskOverallocate,
		UploadSize: n.UploadSize, DaemonListen: n.DaemonListen, DaemonSFTP: n.DaemonSFTP, DaemonBase: n.DaemonBase,
		CreatedAt: api.Atom(n.CreatedAt), UpdatedAt: api.Atom(n.UpdatedAt), AllocatedResources: res,
	}
	if sums != nil {
		attrs.SumMemory, attrs.SumDisk = &sums[0], &sums[1]
	}
	it := api.NewItem("node", attrs)
	if inc.Has("allocations") {
		if !t.can(auth.ResourceAllocations) {
			it.With("allocations", api.Null{})
		} else {
			var allocs []models.Allocation
			if err := t.h.DB.SelectContext(t.ctx, &allocs, "SELECT * FROM allocations WHERE node_id = ?", n.ID); err != nil {
				return it, err
			}
			list := api.List{}
			for i := range allocs {
				a, err := t.allocation(&allocs[i], inc.Sub("allocations"))
				if err != nil {
					return it, err
				}
				list.Data = append(list.Data, a)
			}
			it.With("allocations", list)
		}
	}
	if inc.Has("location") {
		if !t.can(auth.ResourceLocations) {
			it.With("location", api.Null{})
		} else {
			var l models.Location
			if err := t.h.DB.GetContext(t.ctx, &l, "SELECT * FROM locations WHERE id = ?", n.LocationID); err != nil {
				return it, err
			}
			li, err := t.location(&l, inc.Sub("location"))
			if err != nil {
				return it, err
			}
			it.With("location", li)
		}
	}
	if inc.Has("servers") {
		if !t.can(auth.ResourceServers) {
			it.With("servers", api.Null{})
		} else {
			var servers []models.Server
			if err := t.h.DB.SelectContext(t.ctx, &servers, "SELECT * FROM servers WHERE node_id = ?", n.ID); err != nil {
				return it, err
			}
			list, err := t.serverList(servers, inc.Sub("servers"))
			if err != nil {
				return it, err
			}
			it.With("servers", list)
		}
	}
	return it, nil
}

// ---- Allocations ----

type allocationAttrs struct {
	ID       uint32  `json:"id"`
	IP       string  `json:"ip"`
	Alias    *string `json:"alias"`
	Port     uint32  `json:"port"`
	Notes    *string `json:"notes"`
	Assigned bool    `json:"assigned"`
}

func (t *tctx) allocation(a *models.Allocation, inc api.Includes) (api.Item, error) {
	it := api.NewItem("allocation", allocationAttrs{a.ID, a.IP, a.IPAlias, a.Port, a.Notes, a.ServerID != nil})
	if inc.Has("node") {
		if !t.can(auth.ResourceNodes) {
			it.With("node", api.Null{})
		} else {
			var n models.Node
			if err := t.h.DB.GetContext(t.ctx, &n, "SELECT * FROM nodes WHERE id = ?", a.NodeID); err != nil {
				return it, err
			}
			ni, err := t.node(&n, inc.Sub("node"))
			if err != nil {
				return it, err
			}
			it.With("node", ni)
		}
	}
	if inc.Has("server") {
		if !t.can(auth.ResourceServers) || a.ServerID == nil {
			it.With("server", api.Null{})
		} else {
			var s models.Server
			if err := t.h.DB.GetContext(t.ctx, &s, "SELECT * FROM servers WHERE id = ?", *a.ServerID); err != nil {
				return it, err
			}
			si, err := t.server(&s, inc.Sub("server"))
			if err != nil {
				return it, err
			}
			it.With("server", si)
		}
	}
	return it, nil
}

// ---- Nests ----

type nestAttrs struct {
	ID          uint32  `json:"id"`
	UUID        string  `json:"uuid"`
	Author      string  `json:"author"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	CreatedAt   *string `json:"created_at"`
	UpdatedAt   *string `json:"updated_at"`
}

func (t *tctx) nest(n *models.Nest, inc api.Includes) (api.Item, error) {
	it := api.NewItem("nest", nestAttrs{n.ID, n.UUID, n.Author, n.Name, n.Description, api.Atom(n.CreatedAt), api.Atom(n.UpdatedAt)})
	if inc.Has("eggs") {
		if !t.can(auth.ResourceEggs) {
			it.With("eggs", api.Null{})
		} else {
			var eggs []models.Egg
			if err := t.h.DB.SelectContext(t.ctx, &eggs, "SELECT * FROM eggs WHERE nest_id = ?", n.ID); err != nil {
				return it, err
			}
			list := api.List{}
			for i := range eggs {
				e, err := t.egg(&eggs[i], inc.Sub("eggs"))
				if err != nil {
					return it, err
				}
				list.Data = append(list.Data, e)
			}
			it.With("eggs", list)
		}
	}
	if inc.Has("servers") {
		if !t.can(auth.ResourceServers) {
			it.With("servers", api.Null{})
		} else {
			var servers []models.Server
			if err := t.h.DB.SelectContext(t.ctx, &servers, "SELECT * FROM servers WHERE nest_id = ?", n.ID); err != nil {
				return it, err
			}
			list, err := t.serverList(servers, inc.Sub("servers"))
			if err != nil {
				return it, err
			}
			it.With("servers", list)
		}
	}
	return it, nil
}

// ---- Eggs ----

type eggConfig struct {
	Files        any             `json:"files"`
	Startup      any             `json:"startup"`
	Stop         *string         `json:"stop"`
	Logs         any             `json:"logs"`
	FileDenylist json.RawMessage `json:"file_denylist"`
	Extends      *uint32         `json:"extends"`
}

type eggScript struct {
	Privileged bool    `json:"privileged"`
	Install    *string `json:"install"`
	Entry      string  `json:"entry"`
	Container  string  `json:"container"`
	Extends    *uint32 `json:"extends"`
}

type eggAttrs struct {
	ID           uint32          `json:"id"`
	UUID         string          `json:"uuid"`
	Name         string          `json:"name"`
	Nest         uint32          `json:"nest"`
	Author       string          `json:"author"`
	Description  *string         `json:"description"`
	DockerImage  string          `json:"docker_image"`
	DockerImages json.RawMessage `json:"docker_images"`
	Config       eggConfig       `json:"config"`
	Startup      *string         `json:"startup"`
	Script       eggScript       `json:"script"`
	CreatedAt    *string         `json:"created_at"`
	UpdatedAt    *string         `json:"updated_at"`
}

// phpJSONDecode mimics json_decode($s, true): nil for null/invalid input.
func phpJSONDecode(s *string) any {
	if s == nil {
		return nil
	}
	v, err := orderedmap.Decode([]byte(*s))
	if err != nil {
		return nil
	}
	return v
}

func rawOrNull(j models.JSON) json.RawMessage {
	if j == nil {
		return json.RawMessage("null")
	}
	return json.RawMessage(j)
}

// firstDockerImage returns Arr::first of the docker_images map (or list).
func firstDockerImage(j models.JSON) string {
	if j == nil {
		return ""
	}
	var list []string
	if err := json.Unmarshal(j, &list); err == nil {
		if len(list) > 0 {
			return list[0]
		}
		return ""
	}
	om := orderedmap.New()
	if err := json.Unmarshal(j, om); err == nil && om.Len() > 0 {
		v, _ := om.Get(om.Keys()[0])
		s, _ := v.(string)
		return s
	}
	return ""
}

func (t *tctx) egg(e *models.Egg, inc api.Includes) (api.Item, error) {
	var files any = phpJSONDecode(e.ConfigFiles)
	if isEmptyPHP(files) {
		files = struct{}{}
	}
	it := api.NewItem("egg", eggAttrs{
		ID: e.ID, UUID: e.UUID, Name: e.Name, Nest: e.NestID, Author: e.Author, Description: e.Description,
		DockerImage: firstDockerImage(e.DockerImages), DockerImages: rawOrNull(e.DockerImages),
		Config: eggConfig{
			Files: files, Startup: phpJSONDecode(e.ConfigStartup), Stop: e.ConfigStop,
			Logs: phpJSONDecode(e.ConfigLogs), FileDenylist: rawOrNull(e.FileDenylist), Extends: e.ConfigFrom,
		},
		Startup: e.Startup,
		Script: eggScript{
			Privileged: e.ScriptIsPrivileged, Install: e.ScriptInstall, Entry: e.ScriptEntry,
			Container: e.ScriptContainer, Extends: e.CopyScriptFrom,
		},
		CreatedAt: api.Atom(e.CreatedAt), UpdatedAt: api.Atom(e.UpdatedAt),
	})
	for _, name := range []string{"nest", "servers", "config", "script", "variables"} {
		if !inc.Has(name) {
			continue
		}
		switch name {
		case "nest":
			if !t.can(auth.ResourceNests) {
				it.With(name, api.Null{})
				continue
			}
			var n models.Nest
			if err := t.h.DB.GetContext(t.ctx, &n, "SELECT * FROM nests WHERE id = ?", e.NestID); err != nil {
				return it, err
			}
			ni, err := t.nest(&n, inc.Sub(name))
			if err != nil {
				return it, err
			}
			it.With(name, ni)
		case "servers":
			if !t.can(auth.ResourceServers) {
				it.With(name, api.Null{})
				continue
			}
			var servers []models.Server
			if err := t.h.DB.SelectContext(t.ctx, &servers, "SELECT * FROM servers WHERE egg_id = ?", e.ID); err != nil {
				return it, err
			}
			list, err := t.serverList(servers, inc.Sub(name))
			if err != nil {
				return it, err
			}
			it.With(name, list)
		case "config":
			if e.ConfigFrom == nil {
				it.With(name, api.Null{})
				continue
			}
			resolved, err := t.h.resolveEggInheritance(t.ctx, e)
			if err != nil {
				return it, err
			}
			it.With(name, api.Item{Attributes: map[string]any{
				"files":   phpJSONDecodeObject(resolved.ConfigFiles),
				"startup": phpJSONDecodeObject(resolved.ConfigStartup),
				"stop":    resolved.ConfigStop,
				"logs":    phpJSONDecodeObject(resolved.ConfigLogs),
			}})
		case "script":
			if e.CopyScriptFrom == nil {
				it.With(name, api.Null{})
				continue
			}
			resolved, err := t.h.resolveEggInheritance(t.ctx, e)
			if err != nil {
				return it, err
			}
			it.With(name, api.Item{Attributes: map[string]any{
				"privileged": e.ScriptIsPrivileged,
				"install":    resolved.ScriptInstall,
				"entry":      resolved.ScriptEntry,
				"container":  resolved.ScriptContainer,
			}})
		case "variables":
			if !t.can(auth.ResourceEggs) {
				it.With(name, api.Null{})
				continue
			}
			var vars []models.EggVariable
			if err := t.h.DB.SelectContext(t.ctx, &vars, "SELECT * FROM egg_variables WHERE egg_id = ?", e.ID); err != nil {
				return it, err
			}
			list := api.List{}
			for i := range vars {
				list.Data = append(list.Data, api.NewItem("egg_variable", eggVariableArray(&vars[i], nil, false)))
			}
			it.With(name, list)
		}
	}
	return it, nil
}

// phpJSONDecodeObject mimics json_decode($s) without assoc: same JSON output.
func phpJSONDecodeObject(s *string) any {
	if s == nil {
		return nil
	}
	v, err := orderedmap.DecodeObjects([]byte(*s))
	if err != nil {
		return nil
	}
	return v
}

func isEmptyPHP(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case map[string]any:
		return len(t) == 0
	case *orderedmap.Map:
		return t.Len() == 0
	case []any:
		return len(t) == 0
	case json.Number:
		f, _ := t.Float64()
		return f == 0
	case string:
		return t == "" || t == "0"
	case bool:
		return !t
	case float64:
		return t == 0
	}
	return false
}

// eggVariableArray is EggVariable::toArray(), optionally with server_value
// (the Server::variables() relation adds it).
func eggVariableArray(v *models.EggVariable, serverValue *string, withServerValue bool) *orderedmap.Map {
	m := orderedmap.New()
	m.Set("id", v.ID)
	m.Set("egg_id", v.EggID)
	m.Set("name", v.Name)
	m.Set("description", v.Description)
	m.Set("env_variable", v.EnvVariable)
	m.Set("default_value", v.DefaultValue)
	m.Set("user_viewable", v.UserViewable)
	m.Set("user_editable", v.UserEditable)
	m.Set("rules", v.Rules)
	m.Set("created_at", api.LaravelDate(v.CreatedAt))
	m.Set("updated_at", api.LaravelDate(v.UpdatedAt))
	if withServerValue {
		m.Set("server_value", serverValue)
	}
	return m
}

// ---- Subusers ----

type subuserAttrs struct {
	ID          uint32          `json:"id"`
	UserID      uint32          `json:"user_id"`
	ServerID    uint32          `json:"server_id"`
	Permissions json.RawMessage `json:"permissions"`
	CreatedAt   *string         `json:"created_at"`
	UpdatedAt   *string         `json:"updated_at"`
}

func (t *tctx) subuser(s *models.Subuser, inc api.Includes) (api.Item, error) {
	it := api.NewItem("subuser", subuserAttrs{s.ID, s.UserID, s.ServerID, rawOrNull(s.Permissions), api.Atom(s.CreatedAt), api.Atom(s.UpdatedAt)})
	if inc.Has("user") {
		if !t.can(auth.ResourceUsers) {
			it.With("user", api.Null{})
		} else {
			var u models.User
			if err := t.h.DB.GetContext(t.ctx, &u, "SELECT * FROM users WHERE id = ?", s.UserID); err != nil {
				return it, err
			}
			ui, err := t.user(&u, inc.Sub("user"))
			if err != nil {
				return it, err
			}
			it.With("user", ui)
		}
	}
	if inc.Has("server") {
		if !t.can(auth.ResourceServers) {
			it.With("server", api.Null{})
		} else {
			var srv models.Server
			if err := t.h.DB.GetContext(t.ctx, &srv, "SELECT * FROM servers WHERE id = ?", s.ServerID); err != nil {
				return it, err
			}
			si, err := t.server(&srv, inc.Sub("server"))
			if err != nil {
				return it, err
			}
			it.With("server", si)
		}
	}
	return it, nil
}

// ---- Databases ----

type databaseAttrs struct {
	ID             uint32  `json:"id"`
	Server         uint32  `json:"server"`
	Host           uint32  `json:"host"`
	Database       string  `json:"database"`
	Username       string  `json:"username"`
	Remote         string  `json:"remote"`
	MaxConnections *int32  `json:"max_connections"`
	CreatedAt      *string `json:"created_at"`
	UpdatedAt      *string `json:"updated_at"`
}

func (t *tctx) database(d *models.Database, inc api.Includes) (api.Item, error) {
	it := api.NewItem("server_database", databaseAttrs{
		d.ID, d.ServerID, d.DatabaseHostID, d.Database, d.Username, d.Remote, d.MaxConnections,
		api.AtomLocal(d.CreatedAt), api.AtomLocal(d.UpdatedAt),
	})
	if inc.Has("password") {
		pw, err := t.h.Enc.DecryptString(d.Password)
		if err != nil {
			return it, fmt.Errorf("decrypting database password: %w", err)
		}
		it.With("password", api.NewItem("database_password", map[string]string{"password": pw}))
	}
	if inc.Has("host") {
		if !t.can(auth.ResourceDatabaseHosts) {
			it.With("host", api.Null{})
		} else {
			var dh models.DatabaseHost
			if err := t.h.DB.GetContext(t.ctx, &dh, "SELECT * FROM database_hosts WHERE id = ?", d.DatabaseHostID); err != nil {
				return it, err
			}
			hi, err := t.databaseHost(&dh, inc.Sub("host"))
			if err != nil {
				return it, err
			}
			it.With("host", hi)
		}
	}
	return it, nil
}

type databaseHostAttrs struct {
	ID        uint32  `json:"id"`
	Name      string  `json:"name"`
	Host      string  `json:"host"`
	Port      uint32  `json:"port"`
	Username  string  `json:"username"`
	Node      *uint32 `json:"node"`
	CreatedAt *string `json:"created_at"`
	UpdatedAt *string `json:"updated_at"`
}

func (t *tctx) databaseHost(d *models.DatabaseHost, inc api.Includes) (api.Item, error) {
	it := api.NewItem("database_host", databaseHostAttrs{d.ID, d.Name, d.Host, d.Port, d.Username, d.NodeID, api.AtomLocal(d.CreatedAt), api.AtomLocal(d.UpdatedAt)})
	if inc.Has("databases") {
		if !t.can(auth.ResourceServerDatabases) {
			it.With("databases", api.Null{})
		} else {
			var dbs []models.Database
			if err := t.h.DB.SelectContext(t.ctx, &dbs, "SELECT * FROM `databases` WHERE database_host_id = ?", d.ID); err != nil {
				return it, err
			}
			list := api.List{}
			for i := range dbs {
				di, err := t.database(&dbs[i], inc.Sub("databases"))
				if err != nil {
					return it, err
				}
				list.Data = append(list.Data, di)
			}
			it.With("databases", list)
		}
	}
	return it, nil
}

// withLoadedMounts adds the node's mounts the way Mount::toArray() renders
// them through the mount_node relation.
func (t *tctx) withLoadedMounts(it api.Item, nodeID uint32) (api.Item, error) {
	var mounts []models.Mount
	if err := t.h.DB.SelectContext(t.ctx, &mounts, "SELECT m.* FROM mounts m JOIN mount_node mn ON mn.mount_id = m.id WHERE mn.node_id = ?", nodeID); err != nil {
		return it, err
	}
	list := make([]*orderedmap.Map, 0, len(mounts))
	for _, m := range mounts {
		o := orderedmap.New()
		o.Set("id", m.ID)
		o.Set("uuid", m.UUID)
		o.Set("name", m.Name)
		o.Set("description", m.Description)
		o.Set("source", m.Source)
		o.Set("target", m.Target)
		o.Set("read_only", m.ReadOnly)
		o.Set("user_mountable", m.UserMountable)
		o.Set("laravel_through_key", nodeID)
		list = append(list, o)
	}
	attrs := it.Attributes.(nodeAttrs)
	attrs.Mounts = &list
	it.Attributes = attrs
	return it, nil
}
