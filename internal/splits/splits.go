// Package splits lets a server owner split part of a server's memory,
// disk and CPU (and optionally database and backup limits) into a
// new server on the same node, and merge it back by deleting it. Admins
// turn the feature on and set how many splits a server may have and the
// minimum and maximum size of a split. Links between servers are kept in
// phoenix_server_splits.
package splits

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
	"github.com/sylphiras/phoenix-panel/internal/servers"
	"github.com/sylphiras/phoenix-panel/internal/settings"
)

// Setting keys.
const (
	KeyEnabled   = "phoenix:split:enabled"
	KeyMaxSplits = "phoenix:split:max_splits"
	KeyMinMemory = "phoenix:split:min_memory"
	KeyMinDisk   = "phoenix:split:min_disk"
	KeyMinCPU    = "phoenix:split:min_cpu"
	KeyMaxMemory = "phoenix:split:max_memory"
	KeyMaxDisk   = "phoenix:split:max_disk"
	KeyMaxCPU    = "phoenix:split:max_cpu"
)

func init() {
	settings.RegisterDefaults(map[string]string{
		KeyEnabled:   "false",
		KeyMaxSplits: "2",
		KeyMinMemory: "512",
		KeyMinDisk:   "1024",
		KeyMinCPU:    "25",
		KeyMaxMemory: "0",
		KeyMaxDisk:   "0",
		KeyMaxCPU:    "0",
	})
}

// Limits are the admin's split rules. A maximum of 0 means no maximum.
type Limits struct {
	Enabled   bool  `json:"enabled"`
	MaxSplits int64 `json:"max_splits"`
	MinMemory int64 `json:"min_memory"`
	MinDisk   int64 `json:"min_disk"`
	MinCPU    int64 `json:"min_cpu"`
	MaxMemory int64 `json:"max_memory"`
	MaxDisk   int64 `json:"max_disk"`
	MaxCPU    int64 `json:"max_cpu"`
}

// Service creates and removes splits.
type Service struct {
	DB       *sqlx.DB
	Settings *settings.Store
	Servers  *servers.Service
}

// Limits reads the current rules.
func (s *Service) Limits(ctx context.Context) Limits {
	return Limits{
		Enabled:   s.Settings.Bool(ctx, KeyEnabled),
		MaxSplits: s.Settings.Int(ctx, KeyMaxSplits, 2),
		MinMemory: s.Settings.Int(ctx, KeyMinMemory, 512),
		MinDisk:   s.Settings.Int(ctx, KeyMinDisk, 1024),
		MinCPU:    s.Settings.Int(ctx, KeyMinCPU, 25),
		MaxMemory: s.Settings.Int(ctx, KeyMaxMemory, 0),
		MaxDisk:   s.Settings.Int(ctx, KeyMaxDisk, 0),
		MaxCPU:    s.Settings.Int(ctx, KeyMaxCPU, 0),
	}
}

// Child is a server split off another one.
type Child struct {
	ID         uint32     `db:"id" json:"-"`
	UUID       string     `db:"uuid" json:"uuid"`
	Identifier string     `db:"uuidShort" json:"identifier"`
	Name       string     `db:"name" json:"name"`
	Memory     int64      `db:"memory" json:"memory"`
	Disk       int64      `db:"disk" json:"disk"`
	CPU        int64      `db:"cpu" json:"cpu"`
	Databases  *int64     `db:"database_limit" json:"database_limit"`
	Backups    int64      `db:"backup_limit" json:"backup_limit"`
	Allocs     *int64     `db:"allocation_limit" json:"allocation_limit"`
	EggName    string     `db:"egg_name" json:"egg"`
	CreatedAt  *time.Time `db:"split_at" json:"created_at"`
}

// Children lists the servers split off parent.
func (s *Service) Children(ctx context.Context, parentID uint32) ([]Child, error) {
	out := []Child{}
	err := s.DB.SelectContext(ctx, &out, `SELECT servers.id, servers.uuid, servers.uuidShort, servers.name, servers.memory, servers.disk, servers.cpu,
		servers.database_limit, servers.backup_limit, servers.allocation_limit, eggs.name AS egg_name, phoenix_server_splits.created_at AS split_at
		FROM phoenix_server_splits JOIN servers ON servers.id = phoenix_server_splits.server_id JOIN eggs ON eggs.id = servers.egg_id
		WHERE phoenix_server_splits.parent_id = ? ORDER BY phoenix_server_splits.created_at, servers.id`, parentID)
	return out, err
}

// Parent returns the server a split was made from, or nil.
func (s *Service) Parent(ctx context.Context, serverID uint32) (*models.Server, error) {
	var p models.Server
	err := s.DB.GetContext(ctx, &p, "SELECT servers.* FROM phoenix_server_splits JOIN servers ON servers.id = phoenix_server_splits.parent_id WHERE phoenix_server_splits.server_id = ?", serverID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

// Request is a new split.
type Request struct {
	Name      string
	EggID     uint32
	Memory    int64
	Disk      int64
	CPU       int64
	Databases int64
	Backups   int64
}

func display(msg string, args ...any) error {
	return api.Display("DisplayException", fmt.Sprintf(msg, args...))
}

// headroom returns how much of a feature limit the parent can give away:
// its limit minus what it uses. A nil (unlimited) limit cannot be split.
func headroom(limit *uint32, used int64) int64 {
	if limit == nil {
		return 0
	}
	if v := int64(*limit) - used; v > 0 {
		return v
	}
	return 0
}

// Usage is what the parent uses of its feature limits.
type Usage struct {
	Databases   int64 `db:"databases" json:"databases"`
	Backups     int64 `db:"backups" json:"backups"`
	Allocations int64 `db:"allocations" json:"allocations"`
}

// UsageOf counts a server's databases, backups and allocations.
func (s *Service) UsageOf(ctx context.Context, q sqlx.QueryerContext, id uint32) (Usage, error) {
	var u Usage
	err := sqlx.GetContext(ctx, q, &u, `SELECT
		(SELECT COUNT(*) FROM `+"`databases`"+` WHERE server_id = ?) AS `+"`databases`"+`,
		(SELECT COUNT(*) FROM backups WHERE server_id = ? AND deleted_at IS NULL) AS backups,
		(SELECT COUNT(*) FROM allocations WHERE server_id = ?) AS allocations`, id, id, id)
	return u, err
}

// Available is how much a new split may take from the parent.
type Available struct {
	Memory    int64 `json:"memory"`
	Disk      int64 `json:"disk"`
	CPU       int64 `json:"cpu"`
	Databases int64 `json:"databases"`
	Backups   int64 `json:"backups"`
	// UnlimitedCPU is true when the parent has no CPU limit, so the split
	// may set any CPU limit without taking from the parent.
	UnlimitedCPU bool `json:"unlimited_cpu"`
}

// AvailableFor reports what a split of parent may take, leaving the parent
// at least the minimum size.
func (s *Service) AvailableFor(ctx context.Context, parent *models.Server, l Limits) (Available, error) {
	u, err := s.UsageOf(ctx, s.DB, parent.ID)
	if err != nil {
		return Available{}, err
	}
	a := Available{
		Memory:    max(0, int64(parent.Memory)-l.MinMemory),
		Disk:      max(0, int64(parent.Disk)-l.MinDisk),
		Databases: headroom(parent.DatabaseLimit, u.Databases),
		Backups:   headroom(&parent.BackupLimit, u.Backups),
	}
	if parent.CPU == 0 {
		a.UnlimitedCPU = true
		a.CPU = l.MaxCPU
	} else {
		a.CPU = max(0, int64(parent.CPU)-max(l.MinCPU, 1))
	}
	if l.MaxMemory > 0 {
		a.Memory = min(a.Memory, l.MaxMemory)
	}
	if l.MaxDisk > 0 {
		a.Disk = min(a.Disk, l.MaxDisk)
	}
	if l.MaxCPU > 0 && !a.UnlimitedCPU {
		a.CPU = min(a.CPU, l.MaxCPU)
	}
	return a, nil
}

// Check reports why parent cannot be split at all, or nil.
func (s *Service) Check(ctx context.Context, parent *models.Server, l Limits) error {
	if !l.Enabled {
		return display("Server splitting is turned off on this panel.")
	}
	if p, err := s.Parent(ctx, parent.ID); err != nil {
		return err
	} else if p != nil {
		return display("This server was split off %s and cannot be split again.", p.Name)
	}
	if servers.IsSuspended(parent) {
		return display("A suspended server cannot be split.")
	}
	if !servers.IsInstalled(parent) {
		return display("The server must finish installing before it can be split.")
	}
	var transfers int
	if err := s.DB.GetContext(ctx, &transfers, "SELECT COUNT(*) FROM server_transfers WHERE server_id = ? AND successful IS NULL", parent.ID); err != nil {
		return err
	}
	if transfers > 0 {
		return display("A server cannot be split while it is being transferred.")
	}
	if parent.Memory == 0 || parent.Disk == 0 {
		return display("Servers with unlimited memory or disk cannot be split.")
	}
	children, err := s.Children(ctx, parent.ID)
	if err != nil {
		return err
	}
	// A maximum of 0 means no limit.
	if l.MaxSplits > 0 && int64(len(children)) >= l.MaxSplits {
		return display("This server already has the most splits allowed (%d).", l.MaxSplits)
	}
	return nil
}

// Create splits a new server off parent.
func (s *Service) Create(ctx context.Context, parent *models.Server, req Request) (*models.Server, error) {
	l := s.Limits(ctx)
	if err := s.Check(ctx, parent, l); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 191 {
		return nil, display("The name must be between 1 and 191 characters.")
	}
	avail, err := s.AvailableFor(ctx, parent, l)
	if err != nil {
		return nil, err
	}
	if req.Memory < l.MinMemory || req.Memory < 1 {
		return nil, display("A split needs at least %d MB of memory.", max(l.MinMemory, 1))
	}
	if req.Memory > avail.Memory {
		return nil, display("At most %d MB of memory can be split off this server.", avail.Memory)
	}
	if req.Disk < l.MinDisk || req.Disk < 1 {
		return nil, display("A split needs at least %d MB of disk.", max(l.MinDisk, 1))
	}
	if req.Disk > avail.Disk {
		return nil, display("At most %d MB of disk can be split off this server.", avail.Disk)
	}
	if avail.UnlimitedCPU {
		if req.CPU < 0 || (req.CPU > 0 && req.CPU < l.MinCPU) || (l.MaxCPU > 0 && (req.CPU == 0 || req.CPU > l.MaxCPU)) {
			return nil, display("The CPU limit must be between %d%% and %s.", l.MinCPU, maxText(l.MaxCPU))
		}
	} else {
		if req.CPU < max(l.MinCPU, 1) {
			return nil, display("A split needs a CPU limit of at least %d%%.", max(l.MinCPU, 1))
		}
		if req.CPU > avail.CPU {
			return nil, display("At most %d%% CPU can be split off this server.", avail.CPU)
		}
	}
	if req.Databases < 0 || req.Databases > avail.Databases || req.Backups < 0 || req.Backups > avail.Backups {
		return nil, display("This server does not have that many spare databases or backups to give.")
	}

	// Egg: the parent's, or another one of the same nest.
	eggID := parent.EggID
	if req.EggID != 0 {
		eggID = req.EggID
	}
	var egg models.Egg
	if err := s.DB.GetContext(ctx, &egg, "SELECT * FROM eggs WHERE id = ? AND nest_id = ?", eggID, parent.NestID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, display("The selected egg is not available for this server.")
		}
		return nil, err
	}
	image, startup := parent.Image, parent.Startup
	env := map[string]any{}
	if egg.ID != parent.EggID {
		image = firstImage(egg.DockerImages)
		startup = ""
		if egg.Startup != nil {
			startup = *egg.Startup
		}
		if image == "" {
			return nil, display("The selected egg has no Docker image.")
		}
	}
	vars, err := servers.Variables(ctx, s.DB, &models.Server{ID: parent.ID, EggID: egg.ID})
	if err != nil {
		return nil, err
	}
	for _, v := range vars {
		if egg.ID == parent.EggID && v.ServerValue != nil {
			env[v.EnvVariable] = *v.ServerValue
		} else {
			env[v.EnvVariable] = v.DefaultValue
		}
	}

	alloc, err := s.freeAllocation(ctx, parent)
	if err != nil {
		return nil, err
	}

	// Take the resources from the parent first, under a row lock, so two
	// splits at once cannot overdraw it.
	cpuTaken := req.CPU
	if avail.UnlimitedCPU {
		cpuTaken = 0
	}
	if err := s.adjust(ctx, parent.ID, -req.Memory, -req.Disk, -cpuTaken, -req.Databases, -req.Backups, l); err != nil {
		return nil, err
	}
	restore := func() {
		if err := s.adjust(context.WithoutCancel(ctx), parent.ID, req.Memory, req.Disk, cpuTaken, req.Databases, req.Backups, l); err != nil {
			s.Servers.Log.Error("returning resources to the parent of a failed split failed", "server", parent.UUID, "error", err)
		}
	}
	// The split gets its one port; it cannot add more unless an admin
	// raises its allocation limit.
	dbLimit, backupLimit, allocLimit := req.Databases, req.Backups, int64(0)
	desc := "Split from " + parent.Name
	child, err := s.Servers.Create(ctx, &servers.CreateInput{
		Name: name, Description: &desc, OwnerID: parent.OwnerID, EggID: egg.ID, Image: image, Startup: startup,
		Environment: env, Memory: req.Memory, Disk: req.Disk, IO: int64(parent.IO), Swap: min(int64(parent.Swap), 0), CPU: req.CPU,
		AllocationID: alloc, StartOnCompletion: false,
		DatabaseLimit: &dbLimit, AllocationLimit: &allocLimit, BackupLimit: &backupLimit,
	}, nil)
	if err != nil {
		restore()
		return nil, err
	}
	if _, err := s.DB.ExecContext(ctx, "INSERT INTO phoenix_server_splits (server_id, parent_id, created_at) VALUES (?, ?, ?)", child.ID, parent.ID, time.Now()); err != nil {
		return nil, err
	}
	s.sync(ctx, parent.ID)
	return child, nil
}

func maxText(v int64) string {
	if v <= 0 {
		return "unlimited"
	}
	return fmt.Sprintf("%d%%", v)
}

// Remove deletes a split server and gives its resources back to parent.
func (s *Service) Remove(ctx context.Context, parent *models.Server, identifier string) (*models.Server, error) {
	var child models.Server
	err := s.DB.GetContext(ctx, &child, `SELECT servers.* FROM phoenix_server_splits JOIN servers ON servers.id = phoenix_server_splits.server_id
		WHERE phoenix_server_splits.parent_id = ? AND (servers.uuidShort = ? OR servers.uuid = ?)`, parent.ID, identifier, identifier)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, api.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var used Usage
	if used, err = s.UsageOf(ctx, s.DB, child.ID); err != nil {
		return nil, err
	}
	if used.Databases > 0 {
		return nil, display("Delete the databases of %s before merging it back.", child.Name)
	}
	if err := s.Servers.Delete(ctx, &child, false); err != nil {
		return nil, err
	}
	cpu := int64(child.CPU)
	if parent.CPU == 0 {
		cpu = 0
	}
	var dbs int64
	if child.DatabaseLimit != nil {
		dbs = int64(*child.DatabaseLimit)
	}
	if err := s.adjust(ctx, parent.ID, int64(child.Memory), int64(child.Disk), cpu, dbs, int64(child.BackupLimit), Limits{}); err != nil {
		return nil, err
	}
	s.sync(ctx, parent.ID)
	return &child, nil
}

// adjust adds the deltas to a server's limits in one locked update. For
// negative deltas it re-checks that the parent keeps its minimums.
func (s *Service) adjust(ctx context.Context, id uint32, memory, disk, cpu, dbs, backups int64, l Limits) error {
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	var cur models.Server
	if err := tx.GetContext(ctx, &cur, "SELECT * FROM servers WHERE id = ? FOR UPDATE", id); err != nil {
		return err
	}
	newMem, newDisk, newCPU := int64(cur.Memory)+memory, int64(cur.Disk)+disk, int64(cur.CPU)+cpu
	if memory < 0 && (newMem < max(l.MinMemory, 1) || newDisk < max(l.MinDisk, 1) || (cur.CPU > 0 && newCPU < max(l.MinCPU, 1))) {
		return display("The server no longer has enough resources for this split.")
	}
	if cur.CPU == 0 {
		newCPU = 0
	}
	addLimit := func(v *uint32, d int64) any {
		if v == nil {
			return nil
		}
		return max(int64(*v)+d, 0)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE servers SET memory = ?, disk = ?, cpu = ?, database_limit = ?, backup_limit = ?, updated_at = ? WHERE id = ?`,
		newMem, newDisk, newCPU, addLimit(cur.DatabaseLimit, dbs), max(int64(cur.BackupLimit)+backups, 0), time.Now(), id); err != nil {
		return err
	}
	return tx.Commit()
}

// sync pushes the parent's new limits to Wings.
func (s *Service) sync(ctx context.Context, id uint32) {
	srv, err := s.Servers.Reload(ctx, id)
	if err != nil {
		return
	}
	node, err := s.Servers.Node(ctx, srv)
	if err != nil {
		return
	}
	if err := s.Servers.Wings.SyncServer(ctx, node, srv.UUID); err != nil {
		s.Servers.Log.Warn("syncing split parent to wings failed", "server", srv.UUID, "error", err)
	}
}

// freeAllocation picks a free port on the parent's node, preferring the IP
// of the parent's primary allocation.
func (s *Service) freeAllocation(ctx context.Context, parent *models.Server) (uint32, error) {
	var ip string
	_ = s.DB.GetContext(ctx, &ip, "SELECT ip FROM allocations WHERE id = ?", parent.AllocationID)
	var id uint32
	err := s.DB.GetContext(ctx, &id, "SELECT id FROM allocations WHERE node_id = ? AND server_id IS NULL ORDER BY ip = ? DESC, port LIMIT 1", parent.NodeID, ip)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, display("There are no free ports on this server's node. Ask an administrator to add allocations.")
	}
	return id, err
}

// firstImage returns the first image of an egg's docker_images object.
func firstImage(raw models.JSON) string {
	m := orderedmap.New()
	if json.Unmarshal(raw, m) != nil {
		var list []string
		if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
			return list[0]
		}
		return ""
	}
	for _, k := range m.Keys() {
		if v, _ := m.Get(k); v != nil {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}
