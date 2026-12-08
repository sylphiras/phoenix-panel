package admin

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

// Mount::$invalidSourcePaths and $invalidTargetPaths.
var (
	invalidSourcePaths = []string{"/etc/pterodactyl", "/var/lib/pterodactyl/volumes", "/srv/daemon-data"}
	invalidTargetPaths = []string{"/home/container"}
)

// mountRules are Mount::getRules (and getRulesForUpdate when ignore is set).
func mountRules(ignore uint32) api.Rules {
	unique := "unique:mounts,name"
	if ignore != 0 {
		unique = fmt.Sprintf("unique:mounts,name,%d,id", ignore)
	}
	return api.Rules{
		{Field: "name", Rules: "required|string|min:2|max:64|" + unique},
		{Field: "description", Rules: "nullable|string|max:191"},
		{Field: "source", Rules: "required|string|not_in:" + strings.Join(invalidSourcePaths, ",")},
		{Field: "target", Rules: "required|string|not_in:" + strings.Join(invalidTargetPaths, ",")},
		{Field: "read_only", Rules: "sometimes|boolean"},
		{Field: "user_mountable", Rules: "sometimes|boolean"},
	}
}

type mountRow struct {
	models.Mount
	Eggs    int `db:"eggs_count" json:"eggs_count"`
	Nodes   int `db:"nodes_count" json:"nodes_count"`
	Servers int `db:"servers_count" json:"servers_count"`
}

const mountSelect = `SELECT mounts.*,
	(SELECT COUNT(*) FROM egg_mount WHERE egg_mount.mount_id = mounts.id) AS eggs_count,
	(SELECT COUNT(*) FROM mount_node WHERE mount_node.mount_id = mounts.id) AS nodes_count,
	(SELECT COUNT(*) FROM mount_server WHERE mount_server.mount_id = mounts.id) AS servers_count
	FROM mounts`

func (h *Handler) listMounts(w http.ResponseWriter, r *http.Request) error {
	rows := []mountRow{}
	if err := h.DB.SelectContext(r.Context(), &rows, mountSelect+" ORDER BY mounts.id"); err != nil {
		return err
	}
	data(w, rows)
	return nil
}

type idName struct {
	ID   uint32 `db:"id" json:"id"`
	Name string `db:"name" json:"name"`
	// Group is the nest of an egg or the location of a node.
	Group string `db:"grp" json:"group"`
}

func (h *Handler) viewMount(w http.ResponseWriter, r *http.Request) error {
	m, err := bind[mountRow](r, h.DB, "mount", mountSelect+" WHERE mounts.id = ?")
	if err != nil {
		return err
	}
	ctx := r.Context()
	eggs, nodes, servers := []idName{}, []idName{}, []idName{}
	if err := h.DB.SelectContext(ctx, &eggs, "SELECT eggs.id, eggs.name, nests.name AS grp FROM egg_mount JOIN eggs ON eggs.id = egg_mount.egg_id JOIN nests ON nests.id = eggs.nest_id WHERE egg_mount.mount_id = ? ORDER BY eggs.id", m.ID); err != nil {
		return err
	}
	if err := h.DB.SelectContext(ctx, &nodes, "SELECT nodes.id, nodes.name, locations.short AS grp FROM mount_node JOIN nodes ON nodes.id = mount_node.node_id JOIN locations ON locations.id = nodes.location_id WHERE mount_node.mount_id = ? ORDER BY nodes.id", m.ID); err != nil {
		return err
	}
	if err := h.DB.SelectContext(ctx, &servers, "SELECT servers.id, servers.name, servers.uuid AS grp FROM mount_server JOIN servers ON servers.id = mount_server.server_id WHERE mount_server.mount_id = ? ORDER BY servers.id", m.ID); err != nil {
		return err
	}
	data(w, map[string]any{"mount": m, "eggs": eggs, "nodes": nodes, "servers": servers})
	return nil
}

func (h *Handler) storeMount(w http.ResponseWriter, r *http.Request) error {
	in, err := h.validate(r, mountRules(0), nil)
	if err != nil {
		return err
	}
	res, err := h.DB.ExecContext(r.Context(), "INSERT INTO mounts (uuid, name, description, source, target, read_only, user_mountable) VALUES (?, ?, ?, ?, ?, ?, ?)",
		uuid.NewString(), in.String("name"), in.StringPtr("description"), in.String("source"), in.String("target"), boolInput(in, "read_only"), boolInput(in, "user_mountable"))
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": map[string]any{"id": id}})
	return nil
}

func (h *Handler) updateMount(w http.ResponseWriter, r *http.Request) error {
	m, err := bind[models.Mount](r, h.DB, "mount", "SELECT * FROM mounts WHERE id = ?")
	if err != nil {
		return err
	}
	in, err := h.validate(r, mountRules(m.ID), nil)
	if err != nil {
		return err
	}
	readOnly, userMountable := m.ReadOnly, m.UserMountable
	if in.Has("read_only") {
		readOnly = boolInput(in, "read_only")
	}
	if in.Has("user_mountable") {
		userMountable = boolInput(in, "user_mountable")
	}
	_, err = h.DB.ExecContext(r.Context(), "UPDATE mounts SET name = ?, description = ?, source = ?, target = ?, read_only = ?, user_mountable = ? WHERE id = ?",
		in.String("name"), in.StringPtr("description"), in.String("source"), in.String("target"), readOnly, userMountable, m.ID)
	if err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

func (h *Handler) deleteMount(w http.ResponseWriter, r *http.Request) error {
	m, err := bind[models.Mount](r, h.DB, "mount", "SELECT * FROM mounts WHERE id = ?")
	if err != nil {
		return err
	}
	tx, err := h.DB.BeginTxx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	for _, q := range []string{"DELETE FROM egg_mount WHERE mount_id = ?", "DELETE FROM mount_node WHERE mount_id = ?",
		"DELETE FROM mount_server WHERE mount_id = ?", "DELETE FROM mounts WHERE id = ?"} {
		if _, err := tx.ExecContext(r.Context(), q, m.ID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

// attach is MountController::addEggs and addNodes.
func (h *Handler) attach(w http.ResponseWriter, r *http.Request, field, table, column, ref string) error {
	m, err := bind[models.Mount](r, h.DB, "mount", "SELECT * FROM mounts WHERE id = ?")
	if err != nil {
		return err
	}
	rules := api.Rules{{Field: field, Rules: "required|array"}, {Field: field + ".*", Rules: "integer|exists:" + ref + ",id"}}
	in, err := h.validate(r, rules, nil)
	if err != nil {
		return err
	}
	ids, _ := in[field].([]any)
	for _, id := range ids {
		if _, err := h.DB.ExecContext(r.Context(), "INSERT IGNORE INTO "+table+" ("+column+", mount_id) VALUES (?, ?)", id, m.ID); err != nil {
			return err
		}
	}
	api.NoContent(w)
	return nil
}

func (h *Handler) addMountEggs(w http.ResponseWriter, r *http.Request) error {
	return h.attach(w, r, "eggs", "egg_mount", "egg_id", "eggs")
}

func (h *Handler) addMountNodes(w http.ResponseWriter, r *http.Request) error {
	return h.attach(w, r, "nodes", "mount_node", "node_id", "nodes")
}

func (h *Handler) detach(w http.ResponseWriter, r *http.Request, routeParam, table, column string) error {
	m, err := bind[models.Mount](r, h.DB, "mount", "SELECT * FROM mounts WHERE id = ?")
	if err != nil {
		return err
	}
	id, err := param(r, routeParam)
	if err != nil {
		return err
	}
	if _, err := h.DB.ExecContext(r.Context(), "DELETE FROM "+table+" WHERE mount_id = ? AND "+column+" = ?", m.ID, id); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

func (h *Handler) deleteMountEgg(w http.ResponseWriter, r *http.Request) error {
	return h.detach(w, r, "egg", "egg_mount", "egg_id")
}

func (h *Handler) deleteMountNode(w http.ResponseWriter, r *http.Request) error {
	return h.detach(w, r, "node", "mount_node", "node_id")
}
