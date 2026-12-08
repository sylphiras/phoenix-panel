package application

import (
	"context"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
	"github.com/sylphiras/phoenix-panel/internal/servers"
)

type serverLimits struct {
	Memory      uint32  `json:"memory"`
	Swap        int32   `json:"swap"`
	Disk        uint32  `json:"disk"`
	IO          uint32  `json:"io"`
	CPU         uint32  `json:"cpu"`
	Threads     *string `json:"threads"`
	OOMDisabled bool    `json:"oom_disabled"`
}

type featureLimits struct {
	Databases   *uint32 `json:"databases"`
	Allocations *uint32 `json:"allocations"`
	Backups     uint32  `json:"backups"`
}

type serverContainer struct {
	StartupCommand string          `json:"startup_command"`
	Image          string          `json:"image"`
	Installed      int             `json:"installed"`
	Environment    *orderedmap.Map `json:"environment"`
	SkipScripts    bool            `json:"skip_scripts"`
}

type serverAttrs struct {
	ID            uint32          `json:"id"`
	ExternalID    *string         `json:"external_id"`
	UUID          string          `json:"uuid"`
	Identifier    string          `json:"identifier"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	Status        *string         `json:"status"`
	Suspended     bool            `json:"suspended"`
	Limits        serverLimits    `json:"limits"`
	FeatureLimits featureLimits   `json:"feature_limits"`
	User          uint32          `json:"user"`
	Node          uint32          `json:"node"`
	Allocation    uint32          `json:"allocation"`
	Nest          uint32          `json:"nest"`
	Egg           uint32          `json:"egg"`
	Container     serverContainer `json:"container"`
	UpdatedAt     *string         `json:"updated_at"`
	CreatedAt     *string         `json:"created_at"`
}

func (t *tctx) serverList(list []models.Server, inc api.Includes) (api.List, error) {
	out := api.List{}
	for i := range list {
		it, err := t.server(&list[i], inc)
		if err != nil {
			return out, err
		}
		out.Data = append(out.Data, it)
	}
	return out, nil
}

func (t *tctx) server(s *models.Server, inc api.Includes) (api.Item, error) {
	env, err := servers.Environment(t.ctx, t.h.DB, s)
	if err != nil {
		return api.Item{}, err
	}
	installed := 0
	if servers.IsInstalled(s) {
		installed = 1
	}
	it := api.NewItem("server", serverAttrs{
		ID: s.ID, ExternalID: s.ExternalID, UUID: s.UUID, Identifier: s.UUIDShort, Name: s.Name,
		Description: s.Description, Status: s.Status, Suspended: servers.IsSuspended(s),
		Limits:        serverLimits{s.Memory, s.Swap, s.Disk, s.IO, s.CPU, s.Threads, s.OOMDisabled},
		FeatureLimits: featureLimits{s.DatabaseLimit, s.AllocationLimit, s.BackupLimit},
		User:          s.OwnerID, Node: s.NodeID, Allocation: s.AllocationID, Nest: s.NestID, Egg: s.EggID,
		Container: serverContainer{s.Startup, s.Image, installed, env, s.SkipScripts},
		UpdatedAt: api.Atom(s.UpdatedAt), CreatedAt: api.Atom(s.CreatedAt),
	})

	order := []string{"allocations", "user", "subusers", "nest", "egg", "variables", "location", "node", "databases", "transfer"}
	for _, name := range order {
		if !inc.Has(name) {
			continue
		}
		sub := inc.Sub(name)
		var rel any
		var err error
		switch name {
		case "allocations":
			rel, err = t.guardList(auth.ResourceAllocations, func() (any, error) {
				var rows []models.Allocation
				if err := t.h.DB.SelectContext(t.ctx, &rows, "SELECT * FROM allocations WHERE server_id = ?", s.ID); err != nil {
					return nil, err
				}
				l := api.List{}
				for i := range rows {
					a, err := t.allocation(&rows[i], sub)
					if err != nil {
						return nil, err
					}
					l.Data = append(l.Data, a)
				}
				return l, nil
			})
		case "user":
			rel, err = t.guardList(auth.ResourceUsers, func() (any, error) {
				var u models.User
				if err := t.h.DB.GetContext(t.ctx, &u, "SELECT * FROM users WHERE id = ?", s.OwnerID); err != nil {
					return nil, err
				}
				return t.user(&u, sub)
			})
		case "subusers":
			rel, err = t.guardList(auth.ResourceUsers, func() (any, error) {
				var rows []models.Subuser
				if err := t.h.DB.SelectContext(t.ctx, &rows, "SELECT * FROM subusers WHERE server_id = ?", s.ID); err != nil {
					return nil, err
				}
				l := api.List{}
				for i := range rows {
					it, err := t.subuser(&rows[i], sub)
					if err != nil {
						return nil, err
					}
					l.Data = append(l.Data, it)
				}
				return l, nil
			})
		case "nest":
			rel, err = t.guardList(auth.ResourceNests, func() (any, error) {
				var n models.Nest
				if err := t.h.DB.GetContext(t.ctx, &n, "SELECT * FROM nests WHERE id = ?", s.NestID); err != nil {
					return nil, err
				}
				return t.nest(&n, sub)
			})
		case "egg":
			rel, err = t.guardList(auth.ResourceEggs, func() (any, error) {
				var e models.Egg
				if err := t.h.DB.GetContext(t.ctx, &e, "SELECT * FROM eggs WHERE id = ?", s.EggID); err != nil {
					return nil, err
				}
				return t.egg(&e, sub)
			})
		case "variables":
			rel, err = t.guardList(auth.ResourceServers, func() (any, error) {
				vars, err := servers.Variables(t.ctx, t.h.DB, s)
				if err != nil {
					return nil, err
				}
				l := api.List{}
				for i := range vars {
					it := api.NewItem("server_variable", eggVariableArray(&vars[i].EggVariable, vars[i].ServerValue, true))
					if sub.Has("parent") {
						it.With("parent", api.Null{})
					}
					l.Data = append(l.Data, it)
				}
				return l, nil
			})
		case "location":
			rel, err = t.guardList(auth.ResourceLocations, func() (any, error) {
				var l models.Location
				if err := t.h.DB.GetContext(t.ctx, &l, "SELECT locations.* FROM locations INNER JOIN nodes ON nodes.location_id = locations.id WHERE nodes.id = ?", s.NodeID); err != nil {
					return nil, err
				}
				return t.location(&l, sub)
			})
		case "node":
			rel, err = t.guardList(auth.ResourceNodes, func() (any, error) {
				var n models.Node
				if err := t.h.DB.GetContext(t.ctx, &n, "SELECT * FROM nodes WHERE id = ?", s.NodeID); err != nil {
					return nil, err
				}
				return t.node(&n, sub)
			})
		case "databases":
			rel, err = t.guardList(auth.ResourceServerDatabases, func() (any, error) {
				var rows []models.Database
				if err := t.h.DB.SelectContext(t.ctx, &rows, "SELECT * FROM `databases` WHERE server_id = ?", s.ID); err != nil {
					return nil, err
				}
				l := api.List{}
				for i := range rows {
					it, err := t.database(&rows[i], sub)
					if err != nil {
						return nil, err
					}
					// Pterodactyl names this collection's resource "databases".
					it.Object = strPtr("databases")
					l.Data = append(l.Data, it)
				}
				return l, nil
			})
		case "transfer":
			// Advertised by Pterodactyl but never implemented there.
			rel = api.Null{}
		}
		if err != nil {
			return it, err
		}
		it.With(name, rel)
	}
	return it, nil
}

func (t *tctx) guardList(resource string, load func() (any, error)) (any, error) {
	if !t.can(resource) {
		return api.Null{}, nil
	}
	return load()
}

func strPtr(s string) *string { return &s }

// resolveEggInheritance fills config_* and script fields from the parent
// eggs (config_from, copy_script_from) as Egg's inherit_* accessors do.
func (h *Handler) resolveEggInheritance(ctx context.Context, e *models.Egg) (*servers.ResolvedEgg, error) {
	return servers.ResolveEgg(ctx, h.DB, e)
}
