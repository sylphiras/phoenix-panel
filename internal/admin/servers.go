package admin

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/servers"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

func (h *Handler) bindServer(r *http.Request) (*models.Server, error) {
	return bind[models.Server](r, h.DB, "server", "SELECT * FROM servers WHERE id = ?")
}

// serverMounts lists the mounts a server can use (MountRepository::
// getMountListForServer: linked to both its egg and its node) and marks
// the attached ones.
func (h *Handler) serverMounts(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	type row struct {
		models.Mount
		Attached bool `db:"attached" json:"attached"`
	}
	rows := []row{}
	err = h.DB.SelectContext(r.Context(), &rows, `SELECT mounts.*, EXISTS(SELECT 1 FROM mount_server ms WHERE ms.mount_id = mounts.id AND ms.server_id = ?) AS attached
		FROM mounts WHERE mounts.id IN (SELECT mount_id FROM egg_mount WHERE egg_id = ?)
		AND mounts.id IN (SELECT mount_id FROM mount_node WHERE node_id = ?) ORDER BY mounts.id`, s.ID, s.EggID, s.NodeID)
	if err != nil {
		return err
	}
	data(w, rows)
	return nil
}

// addServerMount is ServersController::addMount.
func (h *Handler) addServerMount(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	in, err := h.validate(r, api.Rules{{Field: "mount_id", Rules: "required|integer|exists:mounts,id"}}, nil)
	if err != nil {
		return err
	}
	if _, err := h.DB.ExecContext(r.Context(), "INSERT IGNORE INTO mount_server (server_id, mount_id) VALUES (?, ?)", s.ID, in.Int("mount_id")); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

// deleteServerMount is ServersController::deleteMount.
func (h *Handler) deleteServerMount(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	m, err := param(r, "mount")
	if err != nil {
		return err
	}
	if _, err := h.DB.ExecContext(r.Context(), "DELETE FROM mount_server WHERE server_id = ? AND mount_id = ?", s.ID, m); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

// toggleInstall is ServersController::toggleInstall.
func (h *Handler) toggleInstall(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if s.Status != nil && *s.Status == models.ServerStatusInstallFailed {
		return api.Display("DisplayException", "This server was marked as having failed a previous installation. Current status cannot be toggled in this state.")
	}
	var status any
	if servers.IsInstalled(s) {
		status = models.ServerStatusInstalling
	}
	if _, err := h.DB.ExecContext(r.Context(), "UPDATE servers SET status = ?, updated_at = ? WHERE id = ?", status, time.Now(), s.ID); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

// transferServer is Servers/ServerTransferController::transfer.
func (h *Handler) transferServer(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	rules := api.Rules{
		{Field: "node_id", Rules: "required|exists:nodes,id"},
		{Field: "allocation_id", Rules: "required|bail|unique:servers|exists:allocations,id"},
		{Field: "allocation_additional", Rules: "nullable"},
	}
	in, err := h.validate(r, rules, nil)
	if err != nil {
		return err
	}
	ctx := r.Context()
	nodeID, allocationID := uint32(in.Int("node_id")), uint32(in.Int("allocation_id"))
	additional := []uint32{}
	if list, ok := in["allocation_additional"].([]any); ok {
		for _, v := range list {
			additional = append(additional, uint32(api.Input{"v": v}.Int("v")))
		}
	}

	// NodeRepository::getNodeWithResourceUsage + Node::isViable.
	var node struct {
		models.Node
		SumMemory int64 `db:"sum_memory"`
		SumDisk   int64 `db:"sum_disk"`
	}
	if err := h.DB.GetContext(ctx, &node, `SELECT nodes.*, IFNULL((SELECT SUM(memory) FROM servers WHERE node_id = nodes.id), 0) AS sum_memory,
		IFNULL((SELECT SUM(disk) FROM servers WHERE node_id = nodes.id), 0) AS sum_disk FROM nodes WHERE id = ?`, nodeID); err != nil {
		return err
	}
	memLimit := float64(node.Memory) * (1 + float64(node.MemoryOverallocate)/100)
	diskLimit := float64(node.Disk) * (1 + float64(node.DiskOverallocate)/100)
	if float64(node.SumMemory+int64(s.Memory)) > memLimit || float64(node.SumDisk+int64(s.Disk)) > diskLimit {
		return api.Display("DisplayException", "The node you selected does not have the required disk space or memory available to accommodate this server.")
	}

	// Server::validateTransferState.
	var open int
	if err := h.DB.GetContext(ctx, &open, "SELECT COUNT(*) FROM server_transfers WHERE server_id = ? AND successful IS NULL", s.ID); err != nil {
		return err
	}
	if !servers.IsInstalled(s) || (s.Status != nil && *s.Status == models.ServerStatusRestoringBackup) || open > 0 {
		msg := "This server is currently in an unsupported state, please try again later."
		switch {
		case servers.IsSuspended(s):
			msg = "This server is currently suspended and the functionality requested is unavailable."
		case !servers.IsInstalled(s):
			msg = "This server has not yet completed its installation process, please try again later."
		case s.Status != nil && *s.Status == models.ServerStatusRestoringBackup:
			msg = "This server is currently restoring from a backup, please try again later."
		case open > 0:
			msg = "This server is currently being transferred to a new machine, please try again later."
		}
		return api.NewError(http.StatusConflict, "ServerStateConflictException", msg)
	}

	var oldAdditional []uint32
	if err := h.DB.SelectContext(ctx, &oldAdditional, "SELECT id FROM allocations WHERE server_id = ? AND id != ? ORDER BY id", s.ID, s.AllocationID); err != nil {
		return err
	}
	if oldAdditional == nil {
		oldAdditional = []uint32{}
	}
	oldJSON, _ := json.Marshal(oldAdditional)
	newJSON, _ := json.Marshal(additional)

	var source models.Node
	if err := h.DB.GetContext(ctx, &source, "SELECT * FROM nodes WHERE id = ?", s.NodeID); err != nil {
		return err
	}

	tx, err := h.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	now := time.Now()
	if _, err := tx.ExecContext(ctx, `INSERT INTO server_transfers (server_id, successful, old_node, new_node, old_allocation, new_allocation,
		old_additional_allocations, new_additional_allocations, archived, created_at, updated_at) VALUES (?, NULL, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		s.ID, s.NodeID, nodeID, s.AllocationID, allocationID, string(oldJSON), string(newJSON), now, now); err != nil {
		return err
	}
	// assignAllocationsToServer: reserve the unassigned ones on the new node.
	ids := append([]any{}, allocationID)
	for _, a := range additional {
		ids = append(ids, a)
	}
	args := append([]any{s.ID, nodeID}, ids...)
	if _, err := tx.ExecContext(ctx, "UPDATE allocations SET server_id = ? WHERE node_id = ? AND server_id IS NULL AND id IN ("+placeholders(len(ids))+")", args...); err != nil {
		return err
	}
	token, err := wings.NodeJWT(h.Enc, h.Cfg.AppURL, &node.Node, wings.JWTOptions{
		Expires: now.Add(15 * time.Minute), Subject: s.UUID, Scope: "transfer", IdentifiedBy: s.UUID,
	})
	if err != nil {
		return err
	}
	if err := h.Wings.Transfer(ctx, &source, &node.Node, s.UUID, token); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}
