package admin

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

// hostRules are DatabaseHost::$validationRules.
var hostRules = api.Rules{
	{Field: "name", Rules: "required|string|max:191"},
	{Field: "host", Rules: `required|string|regex:/^[\w\-\.]+$/`},
	{Field: "port", Rules: "required|numeric|between:1,65535"},
	{Field: "username", Rules: "required|string|max:32"},
	{Field: "password", Rules: "nullable|string"},
	{Field: "node_id", Rules: "sometimes|nullable|integer|exists:nodes,id"},
}

type hostRow struct {
	models.DatabaseHost
	NodeName  *string `db:"node_name" json:"node_name"`
	Databases int     `db:"databases_count" json:"databases_count"`
}

const hostSelect = `SELECT database_hosts.*, nodes.name AS node_name,
	(SELECT COUNT(*) FROM ` + "`databases`" + ` WHERE databases.database_host_id = database_hosts.id) AS databases_count
	FROM database_hosts LEFT JOIN nodes ON nodes.id = database_hosts.node_id`

func (h *Handler) listHosts(w http.ResponseWriter, r *http.Request) error {
	rows := []hostRow{}
	if err := h.DB.SelectContext(r.Context(), &rows, hostSelect+" ORDER BY database_hosts.id"); err != nil {
		return err
	}
	data(w, rows)
	return nil
}

func (h *Handler) viewHost(w http.ResponseWriter, r *http.Request) error {
	host, err := bind[hostRow](r, h.DB, "host", hostSelect+" WHERE database_hosts.id = ?")
	if err != nil {
		return err
	}
	type dbRow struct {
		ID         uint32  `db:"id" json:"id"`
		Database   string  `db:"database" json:"database"`
		Username   string  `db:"username" json:"username"`
		Remote     string  `db:"remote" json:"remote"`
		MaxConns   *uint32 `db:"max_connections" json:"max_connections"`
		ServerID   uint32  `db:"server_id" json:"server_id"`
		ServerName string  `db:"server_name" json:"server_name"`
	}
	dbs := []dbRow{}
	if err := h.DB.SelectContext(r.Context(), &dbs, "SELECT d.id, d.`database`, d.username, d.remote, d.max_connections, d.server_id, s.name AS server_name FROM `databases` d JOIN servers s ON s.id = d.server_id WHERE d.database_host_id = ? ORDER BY d.id", host.ID); err != nil {
		return err
	}
	data(w, map[string]any{"host": host, "databases": dbs})
	return nil
}

// checkHost is the "SELECT 1 FROM dual" HostCreationService and
// HostUpdateService run to confirm the credentials work.
func checkHost(ctx context.Context, host string, port int64, user, password string) error {
	c := mysql.NewConfig()
	c.User, c.Passwd, c.Net, c.Addr = user, password, "tcp", fmt.Sprintf("%s:%d", host, port)
	c.Timeout = 5 * time.Second
	db, err := sqlx.Open("mysql", c.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var one int
	if err := db.GetContext(ctx, &one, "SELECT 1 FROM dual"); err != nil {
		return api.Display("PDOException", "Could not connect to the database host: "+err.Error())
	}
	return nil
}

func (h *Handler) storeHost(w http.ResponseWriter, r *http.Request) error {
	in, err := h.validate(r, hostRules, nil)
	if err != nil {
		return err
	}
	if err := checkHost(r.Context(), in.String("host"), in.Int("port"), in.String("username"), in.String("password")); err != nil {
		return err
	}
	enc, err := h.Enc.EncryptString(in.String("password"))
	if err != nil {
		return err
	}
	now := time.Now()
	res, err := h.DB.ExecContext(r.Context(), `INSERT INTO database_hosts (name, host, port, username, password, max_databases, node_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?)`, in.String("name"), in.String("host"), in.Int("port"), in.String("username"), enc, in.IntPtr("node_id"), now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": map[string]any{"id": id}})
	return nil
}

func (h *Handler) updateHost(w http.ResponseWriter, r *http.Request) error {
	host, err := bind[models.DatabaseHost](r, h.DB, "host", "SELECT * FROM database_hosts WHERE id = ?")
	if err != nil {
		return err
	}
	in, err := h.validate(r, hostRules, nil)
	if err != nil {
		return err
	}
	// HostUpdateService keeps the stored password when none is given.
	password, enc := in.String("password"), host.Password
	if password != "" {
		if enc, err = h.Enc.EncryptString(password); err != nil {
			return err
		}
	} else if host.Password != "" {
		if password, err = h.Enc.DecryptString(host.Password); err != nil {
			return err
		}
	}
	if err := checkHost(r.Context(), in.String("host"), in.Int("port"), in.String("username"), password); err != nil {
		return err
	}
	nodeID := any(host.NodeID)
	if in.Has("node_id") {
		nodeID = in.IntPtr("node_id")
	}
	_, err = h.DB.ExecContext(r.Context(), "UPDATE database_hosts SET name = ?, host = ?, port = ?, username = ?, password = ?, node_id = ?, updated_at = ? WHERE id = ?",
		in.String("name"), in.String("host"), in.Int("port"), in.String("username"), enc, nodeID, time.Now(), host.ID)
	if err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

// deleteHost is HostDeletionService.
func (h *Handler) deleteHost(w http.ResponseWriter, r *http.Request) error {
	host, err := bind[models.DatabaseHost](r, h.DB, "host", "SELECT * FROM database_hosts WHERE id = ?")
	if err != nil {
		return err
	}
	var n int
	if err := h.DB.GetContext(r.Context(), &n, "SELECT COUNT(*) FROM `databases` WHERE database_host_id = ?", host.ID); err != nil {
		return err
	}
	if n > 0 {
		return api.Display("HasActiveServersException", "Cannot delete a database host server that has active databases linked to it.")
	}
	if _, err := h.DB.ExecContext(r.Context(), "DELETE FROM database_hosts WHERE id = ?", host.ID); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}
