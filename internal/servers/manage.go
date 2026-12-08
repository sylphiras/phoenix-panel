package servers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/databases"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/nodes"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

// Service performs server changes that involve Wings.
type Service struct {
	DB        *sqlx.DB
	Wings     *wings.Client
	Databases *databases.Manager
	Log       *slog.Logger
}

// Node loads the node of a server.
func (s *Service) Node(ctx context.Context, srv *models.Server) (*models.Node, error) {
	var n models.Node
	return &n, s.DB.GetContext(ctx, &n, "SELECT * FROM nodes WHERE id = ?", srv.NodeID)
}

// Reload re-reads a server.
func (s *Service) Reload(ctx context.Context, id uint32) (*models.Server, error) {
	var srv models.Server
	return &srv, s.DB.GetContext(ctx, &srv, "SELECT * FROM servers WHERE id = ?", id)
}

// VariableResult is one validated egg variable value.
type VariableResult struct {
	ID    uint32
	Key   string
	Value *string
}

// ValidateVariables mirrors VariableValidatorService. Admins may set every
// variable; users only viewable and editable ones.
func ValidateVariables(ctx context.Context, db *sqlx.DB, eggID uint32, fields map[string]any, admin bool) ([]VariableResult, error) {
	q := "SELECT * FROM egg_variables WHERE egg_id = ?"
	if !admin {
		q += " AND user_editable = 1 AND user_viewable = 1"
	}
	var vars []models.EggVariable
	if err := db.SelectContext(ctx, &vars, q, eggID); err != nil {
		return nil, err
	}
	env := map[string]any{}
	rules := api.Rules{}
	attrs := map[string]string{}
	for _, v := range vars {
		env[v.EnvVariable] = fields[v.EnvVariable]
		r := ""
		if v.Rules != nil {
			r = *v.Rules
		}
		rules = append(rules, api.FieldRules{Field: "environment." + v.EnvVariable, Rules: r})
		attrs["environment."+v.EnvVariable] = v.Name + " variable"
	}
	in := api.Input{"environment": env}
	val := &api.Validator{DB: db, Attributes: attrs}
	if err := val.Validate(ctx, in, rules); err != nil {
		return nil, err
	}
	out := make([]VariableResult, 0, len(vars))
	for _, v := range vars {
		var value *string
		if raw, ok := fields[v.EnvVariable]; ok && raw != nil {
			s := api.Input{"v": raw}.String("v")
			value = &s
		}
		out = append(out, VariableResult{ID: v.ID, Key: v.EnvVariable, Value: value})
	}
	return out, nil
}

// Deployment is DeploymentObject.
type Deployment struct {
	Dedicated bool
	Locations []int64
	Ports     []string
}

// CreateInput is the validated data of a new server.
type CreateInput struct {
	ExternalID           *string
	Name                 string
	Description          *string
	OwnerID              uint32
	EggID                uint32
	Image                string
	Startup              string
	Environment          map[string]any
	Memory, Disk, IO     int64
	Swap, CPU            int64
	Threads              *string
	SkipScripts          *bool
	OOMDisabled          *bool
	AllocationID         uint32
	AllocationAdditional []uint32
	StartOnCompletion    bool
	DatabaseLimit        *int64
	AllocationLimit      *int64
	BackupLimit          *int64
}

var portRangeRe = regexp.MustCompile(`^(\d{4,5})-(\d{4,5})$`)

func (s *Service) pickAllocation(ctx context.Context, in *CreateInput, d *Deployment) (*models.Allocation, error) {
	found, _, err := nodes.FindViable(ctx, s.DB, d.Locations, in.Memory, in.Disk, nil, 0)
	if err != nil {
		return nil, err
	}
	ids := make([]any, len(found))
	marks := make([]string, len(found))
	for i, n := range found {
		ids[i], marks[i] = n.ID, "?"
	}
	where := []string{"server_id IS NULL", "node_id IN (" + strings.Join(marks, ",") + ")"}
	args := append([]any{}, ids...)

	var portConds []string
	var single []any
	for _, p := range d.Ports {
		if _, err := strconv.Atoi(p); err == nil && strings.Trim(p, "0123456789") == "" {
			single = append(single, p)
		}
		if m := portRangeRe.FindStringSubmatch(p); m != nil {
			lo, _ := strconv.Atoi(m[1])
			hi, _ := strconv.Atoi(m[2])
			if abs(hi-lo) > 1000 {
				return nil, api.Display("DisplayException", "Adding more than 1000 ports in a single range at once is not supported.")
			}
			portConds = append(portConds, "port BETWEEN ? AND ?")
			args = append(args, m[1], m[2])
		}
	}
	if len(single) > 0 {
		portConds = append(portConds, "port IN ("+strings.TrimSuffix(strings.Repeat("?,", len(single)), ",")+")")
		args = append(args, single...)
	}
	if len(portConds) > 0 {
		where = append(where, "("+strings.Join(portConds, " OR ")+")")
	}
	if d.Dedicated {
		var discard []string
		if err := s.DB.SelectContext(ctx, &discard, "SELECT CONCAT_WS('-', node_id, ip) FROM allocations WHERE node_id IN ("+strings.Join(marks, ",")+") AND server_id IS NOT NULL GROUP BY CONCAT(node_id, ip)", ids...); err != nil {
			return nil, err
		}
		if len(discard) > 0 {
			where = append(where, "CONCAT_WS('-', node_id, ip) NOT IN ("+strings.TrimSuffix(strings.Repeat("?,", len(discard)), ",")+")")
			for _, x := range discard {
				args = append(args, x)
			}
		}
	}
	var a models.Allocation
	err = s.DB.GetContext(ctx, &a, "SELECT * FROM allocations WHERE "+strings.Join(where, " AND ")+" ORDER BY RAND() LIMIT 1", args...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, api.Display("NoViableAllocationException", "No allocations satisfying the requirements for automatic deployment were found.")
	}
	return &a, err
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Create mirrors ServerCreationService.
func (s *Service) Create(ctx context.Context, in *CreateInput, d *Deployment) (*models.Server, error) {
	var nodeID uint32
	if d != nil {
		a, err := s.pickAllocation(ctx, in, d)
		if err != nil {
			return nil, err
		}
		in.AllocationID, nodeID = a.ID, a.NodeID
	}
	if nodeID == 0 {
		if err := s.DB.GetContext(ctx, &nodeID, "SELECT node_id FROM allocations WHERE id = ?", in.AllocationID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, api.ErrNotFound
			}
			return nil, err
		}
	}
	var nestID uint32
	if err := s.DB.GetContext(ctx, &nestID, "SELECT nest_id FROM eggs WHERE id = ?", in.EggID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, api.ErrNotFound
		}
		return nil, err
	}
	vars, err := ValidateVariables(ctx, s.DB, in.EggID, in.Environment, true)
	if err != nil {
		return nil, err
	}

	id := uuid.NewString()
	for {
		var n int
		if err := s.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM servers WHERE uuid = ? OR uuidShort = ?", id, id[:8]); err != nil {
			return nil, err
		}
		if n == 0 {
			break
		}
		id = uuid.NewString()
	}
	desc := ""
	if in.Description != nil {
		desc = *in.Description
	}
	skip := in.SkipScripts != nil && *in.SkipScripts
	oom := true
	if in.OOMDisabled != nil {
		oom = *in.OOMDisabled
	}
	orZero := func(p *int64) int64 {
		if p == nil {
			return 0
		}
		return *p
	}
	now := time.Now()
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	res, err := tx.ExecContext(ctx, `INSERT INTO servers (external_id, uuid, uuidShort, node_id, name, description, status, skip_scripts, owner_id,
		memory, swap, disk, io, cpu, threads, oom_disabled, allocation_id, nest_id, egg_id, startup, image,
		database_limit, allocation_limit, backup_limit, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.ExternalID, id, id[:8], nodeID, in.Name, desc, models.ServerStatusInstalling, skip, in.OwnerID,
		in.Memory, in.Swap, in.Disk, in.IO, in.CPU, in.Threads, oom, in.AllocationID, nestID, in.EggID, in.Startup, in.Image,
		orZero(in.DatabaseLimit), orZero(in.AllocationLimit), orZero(in.BackupLimit), now, now)
	if err != nil {
		return nil, err
	}
	sid, _ := res.LastInsertId()
	allocs := append([]uint32{in.AllocationID}, in.AllocationAdditional...)
	marks := strings.TrimSuffix(strings.Repeat("?,", len(allocs)), ",")
	args := []any{sid}
	for _, a := range allocs {
		args = append(args, a)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE allocations SET server_id = ? WHERE id IN ("+marks+")", args...); err != nil {
		return nil, err
	}
	for _, v := range vars {
		val := ""
		if v.Value != nil {
			val = *v.Value
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO server_variables (server_id, variable_id, variable_value) VALUES (?, ?, ?)", sid, v.ID, val); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	srv, err := s.Reload(ctx, uint32(sid))
	if err != nil {
		return nil, err
	}
	node, err := s.Node(ctx, srv)
	if err != nil {
		return nil, err
	}
	if err := s.Wings.CreateServer(ctx, node, srv.UUID, in.StartOnCompletion); err != nil {
		_ = s.Delete(ctx, srv, true)
		return nil, err
	}
	return srv, nil
}

// Delete mirrors ServerDeletionService.
func (s *Service) Delete(ctx context.Context, srv *models.Server, force bool) error {
	node, err := s.Node(ctx, srv)
	if err != nil {
		return err
	}
	if err := s.Wings.DeleteServer(ctx, node, srv.UUID); err != nil {
		var e *api.Error
		if !force && !(errors.As(err, &e) && e.Status == http.StatusNotFound) {
			return err
		}
		s.Log.Warn("deleting server on wings failed", "server", srv.UUID, "error", err)
	}
	var dbs []models.Database
	if err := s.DB.SelectContext(ctx, &dbs, "SELECT * FROM `databases` WHERE server_id = ?", srv.ID); err != nil {
		return err
	}
	for i := range dbs {
		if err := s.Databases.Delete(ctx, &dbs[i]); err != nil {
			if !force {
				return err
			}
			s.Log.Warn("deleting server database failed", "database", dbs[i].ID, "error", err)
			if _, err := s.DB.ExecContext(ctx, "DELETE FROM `databases` WHERE id = ?", dbs[i].ID); err != nil {
				return err
			}
		}
	}
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, "UPDATE allocations SET notes = NULL WHERE server_id = ?", srv.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM servers WHERE id = ?", srv.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// ToggleSuspension mirrors SuspensionService::toggle.
func (s *Service) ToggleSuspension(ctx context.Context, srv *models.Server, suspend bool) error {
	if suspend == IsSuspended(srv) {
		return nil
	}
	var transfers int
	if err := s.DB.GetContext(ctx, &transfers, "SELECT COUNT(*) FROM server_transfers WHERE server_id = ? AND successful IS NULL", srv.ID); err != nil {
		return err
	}
	if transfers > 0 {
		return api.Conflict("Cannot toggle suspension status on a server that is currently being transferred.")
	}
	var status, revert any
	if suspend {
		status = models.ServerStatusSuspended
	} else {
		revert = models.ServerStatusSuspended
	}
	if _, err := s.DB.ExecContext(ctx, "UPDATE servers SET status = ?, updated_at = ? WHERE id = ?", status, time.Now(), srv.ID); err != nil {
		return err
	}
	node, err := s.Node(ctx, srv)
	if err != nil {
		return err
	}
	if err := s.Wings.SyncServer(ctx, node, srv.UUID); err != nil {
		_, _ = s.DB.ExecContext(ctx, "UPDATE servers SET status = ? WHERE id = ?", revert, srv.ID)
		return err
	}
	return nil
}

// Reinstall mirrors ReinstallServerService.
func (s *Service) Reinstall(ctx context.Context, srv *models.Server) error {
	canReinstall := !srv.SkipScripts || (srv.Status != nil && (*srv.Status == models.ServerStatusInstalling || *srv.Status == models.ServerStatusInstallFailed || *srv.Status == models.ServerStatusReinstallFail))
	if !canReinstall {
		return api.Display("DisplayException", "This server is configured to skip its egg's install script. Reinstalling is not available until that setting is disabled.")
	}
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, "UPDATE servers SET status = ?, updated_at = ? WHERE id = ?", models.ServerStatusInstalling, time.Now(), srv.ID); err != nil {
		return err
	}
	node, err := s.Node(ctx, srv)
	if err != nil {
		return err
	}
	if err := s.Wings.ReinstallServer(ctx, node, srv.UUID); err != nil {
		return err
	}
	return tx.Commit()
}

// BuildInput is the data of BuildModificationService.
type BuildInput struct {
	Values            map[string]any // oom_disabled, memory, swap, io, cpu, threads, disk, allocation_id
	AddAllocations    []int64
	RemoveAllocations []int64
	DatabaseLimit     *int64
	AllocationLimit   *int64
	BackupLimit       *int64
	HasDatabaseLimit  bool
	HasAllocLimit     bool
	HasBackupLimit    bool
}

// UpdateBuild mirrors BuildModificationService.
func (s *Service) UpdateBuild(ctx context.Context, srv *models.Server, in *BuildInput) (*models.Server, error) {
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	if len(in.AddAllocations) > 0 || len(in.RemoveAllocations) > 0 {
		var fresh *int64
		if len(in.AddAllocations) > 0 {
			q, args := inClause(in.AddAllocations)
			var ids []int64
			if err := tx.SelectContext(ctx, &ids, "SELECT id FROM allocations WHERE node_id = ? AND id IN ("+q+") AND server_id IS NULL", append([]any{srv.NodeID}, args...)...); err != nil {
				return nil, err
			}
			if len(ids) > 0 {
				fresh = &ids[0]
			}
			if _, err := tx.ExecContext(ctx, "UPDATE allocations SET server_id = ?, notes = NULL WHERE node_id = ? AND id IN ("+q+") AND server_id IS NULL", append([]any{srv.ID, srv.NodeID}, args...)...); err != nil {
				return nil, err
			}
		}
		if len(in.RemoveAllocations) > 0 {
			current := int64(srv.AllocationID)
			if v, ok := in.Values["allocation_id"]; ok && v != nil {
				current = toInt(v)
			}
			for _, a := range in.RemoveAllocations {
				if a == current {
					if fresh == nil {
						return nil, api.Display("DisplayException", "You are attempting to delete the default allocation for this server but there is no fallback allocation to use.")
					}
					in.Values["allocation_id"] = *fresh
				}
			}
			var remove []int64
			for _, a := range in.RemoveAllocations {
				keep := false
				for _, b := range in.AddAllocations {
					if a == b {
						keep = true
					}
				}
				if !keep {
					remove = append(remove, a)
				}
			}
			if len(remove) > 0 {
				q, args := inClause(remove)
				if _, err := tx.ExecContext(ctx, "UPDATE allocations SET notes = NULL, server_id = NULL WHERE node_id = ? AND server_id = ? AND id IN ("+q+")", append([]any{srv.NodeID, srv.ID}, args...)...); err != nil {
					return nil, err
				}
			}
		}
	}
	if v, ok := in.Values["allocation_id"]; ok && v != nil && toInt(v) != int64(srv.AllocationID) {
		var n int
		if err := tx.GetContext(ctx, &n, "SELECT COUNT(*) FROM allocations WHERE id = ? AND server_id = ?", toInt(v), srv.ID); err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, api.Display("DisplayException", "The requested default allocation is not currently assigned to this server.")
		}
	}

	sets, args := []string{}, []any{}
	for _, col := range []string{"oom_disabled", "memory", "swap", "io", "cpu", "threads", "disk", "allocation_id"} {
		if v, ok := in.Values[col]; ok {
			sets, args = append(sets, "`"+col+"` = ?"), append(args, v)
		}
	}
	limit := func(has bool, v *int64, def int64) any {
		if !has {
			return def
		}
		if v == nil {
			return nil
		}
		return *v
	}
	sets = append(sets, "database_limit = ?", "allocation_limit = ?", "backup_limit = ?", "updated_at = ?")
	backup := limit(in.HasBackupLimit, in.BackupLimit, 0)
	if backup == nil {
		backup = 0
	}
	args = append(args, limit(in.HasDatabaseLimit, in.DatabaseLimit, 0), limit(in.HasAllocLimit, in.AllocationLimit, 0), backup, time.Now(), srv.ID)
	if _, err := tx.ExecContext(ctx, "UPDATE servers SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	updated, err := s.Reload(ctx, srv.ID)
	if err != nil {
		return nil, err
	}
	if node, err := s.Node(ctx, updated); err == nil {
		if err := s.Wings.SyncServer(ctx, node, updated.UUID); err != nil {
			s.Log.Warn("syncing server build to wings failed", "server", updated.UUID, "error", err)
		}
	}
	return updated, nil
}

func inClause(ids []int64) (string, []any) {
	args := make([]any, len(ids))
	for i, v := range ids {
		args[i] = v
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(ids)), ","), args
}

func toInt(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case uint32:
		return int64(t)
	}
	return api.Input{"v": v}.Int("v")
}

// UpdateDetails mirrors DetailsModificationService.
func (s *Service) UpdateDetails(ctx context.Context, srv *models.Server, externalID *string, ownerID uint32, name string, description *string) (*models.Server, error) {
	desc := ""
	if description != nil {
		desc = *description
	}
	if _, err := s.DB.ExecContext(ctx, "UPDATE servers SET external_id = ?, owner_id = ?, name = ?, description = ?, updated_at = ? WHERE id = ?",
		externalID, ownerID, name, desc, time.Now(), srv.ID); err != nil {
		return nil, err
	}
	if ownerID != srv.OwnerID {
		var oldUUID string
		if err := s.DB.GetContext(ctx, &oldUUID, "SELECT uuid FROM users WHERE id = ?", srv.OwnerID); err == nil {
			if node, err := s.Node(ctx, srv); err == nil {
				go func() {
					c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					if err := s.Wings.DeauthorizeUser(c, node, oldUUID, []string{srv.UUID}); err != nil {
						s.Log.Warn("revoking sftp access failed", "user", oldUUID, "error", err)
					}
				}()
			}
		}
	}
	return s.Reload(ctx, srv.ID)
}

// StartupInput is the data of StartupModificationService.
type StartupInput struct {
	Environment map[string]any
	EggID       *int64
	Startup     *string
	Image       *string
	SkipScripts *bool
	HasSkip     bool
}

// UpdateStartup mirrors StartupModificationService.
func (s *Service) UpdateStartup(ctx context.Context, srv *models.Server, in *StartupInput, admin bool) (*models.Server, error) {
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if len(in.Environment) > 0 {
		egg := srv.EggID
		if admin && in.EggID != nil {
			egg = uint32(*in.EggID)
		}
		results, err := ValidateVariables(ctx, s.DB, egg, in.Environment, admin)
		if err != nil {
			return nil, err
		}
		for _, r := range results {
			val := ""
			if r.Value != nil {
				val = *r.Value
			}
			now := time.Now()
			res, err := tx.ExecContext(ctx, "UPDATE server_variables SET variable_value = ?, updated_at = ? WHERE server_id = ? AND variable_id = ?", val, now, srv.ID, r.ID)
			if err != nil {
				return nil, err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				var exists int
				_ = tx.GetContext(ctx, &exists, "SELECT COUNT(*) FROM server_variables WHERE server_id = ? AND variable_id = ?", srv.ID, r.ID)
				if exists == 0 {
					if _, err := tx.ExecContext(ctx, "INSERT INTO server_variables (server_id, variable_id, variable_value, created_at, updated_at) VALUES (?, ?, ?, ?, ?)", srv.ID, r.ID, val, now, now); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	if admin {
		sets, args := []string{}, []any{}
		if in.EggID != nil && uint32(*in.EggID) != srv.EggID {
			var nest uint32
			if err := tx.GetContext(ctx, &nest, "SELECT nest_id FROM eggs WHERE id = ?", *in.EggID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil, api.ErrNotFound
				}
				return nil, err
			}
			sets, args = append(sets, "egg_id = ?", "nest_id = ?"), append(args, *in.EggID, nest)
		}
		startup := srv.Startup
		if in.Startup != nil {
			startup = *in.Startup
		}
		image := srv.Image
		if in.Image != nil {
			image = *in.Image
		}
		skip := in.HasSkip
		if in.SkipScripts != nil {
			skip = *in.SkipScripts
		}
		sets = append(sets, "startup = ?", "skip_scripts = ?", "image = ?", "updated_at = ?")
		args = append(args, startup, skip, image, time.Now(), srv.ID)
		if _, err := tx.ExecContext(ctx, "UPDATE servers SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.Reload(ctx, srv.ID)
}

var _ = fmt.Sprintf
