package application

import (
	"fmt"
	"net/http"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/databases"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

func (h *Handler) bindServerDatabase(r *http.Request) (*models.Server, *models.Database, error) {
	s, err := h.bindServer(r)
	if err != nil {
		return nil, nil, err
	}
	d, err := bind[models.Database](r, h.DB, "database", "SELECT * FROM `databases` WHERE id = ? AND server_id = ?", s.ID)
	if err != nil {
		return nil, nil, err
	}
	return s, d, nil
}

func (h *Handler) listServerDatabases(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServerDatabases, auth.Read); err != nil {
		return err
	}
	var rows []models.Database
	if err := h.DB.SelectContext(r.Context(), &rows, "SELECT * FROM `databases` WHERE server_id = ?", s.ID); err != nil {
		return err
	}
	t, inc := h.tc(r), includes(r)
	list := api.List{}
	for i := range rows {
		it, err := t.database(&rows[i], inc)
		if err != nil {
			return err
		}
		list.Data = append(list.Data, it)
	}
	api.WriteJSON(w, http.StatusOK, list)
	return nil
}

func (h *Handler) viewServerDatabase(w http.ResponseWriter, r *http.Request) error {
	_, d, err := h.bindServerDatabase(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServerDatabases, auth.Read); err != nil {
		return err
	}
	it, err := h.tc(r).database(d, includes(r))
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) storeServerDatabase(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServerDatabases, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	name := databases.UniqueName(in.String("database"), s.ID)
	v := h.validator()
	v.Attributes = map[string]string{"host": "Database Host Server ID", "remote": "Remote Connection String", "database": "Database Name"}
	if err := v.Validate(r.Context(), in, api.Rules{
		{Field: "database", Rules: "required|alpha_dash|min:1|max:48", Extra: []api.Rule{uniqueDatabase{h: h, serverID: s.ID, name: name}}},
		{Field: "remote", Rules: `required|string|regex:/^[0-9%.]{1,15}$/`},
		{Field: "host", Rules: "required|integer|exists:database_hosts,id"},
	}); err != nil {
		return err
	}
	d, err := h.Databases.Create(r.Context(), s, uint32(in.Int("host")), name, in.String("remote"), true)
	if err != nil {
		return err
	}
	it, err := h.tc(r).database(d, includes(r))
	if err != nil {
		return err
	}
	return created(w, r, it, fmt.Sprintf("/servers/%d/databases/%d", s.ID, d.ID))
}

func (h *Handler) resetServerDatabasePassword(w http.ResponseWriter, r *http.Request) error {
	_, d, err := h.bindServerDatabase(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServerDatabases, auth.Write); err != nil {
		return err
	}
	if _, err := h.Databases.RotatePassword(r.Context(), d); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

func (h *Handler) deleteServerDatabase(w http.ResponseWriter, r *http.Request) error {
	_, d, err := h.bindServerDatabase(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServerDatabases, auth.Write); err != nil {
		return err
	}
	if err := h.Databases.Delete(r.Context(), d); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}
