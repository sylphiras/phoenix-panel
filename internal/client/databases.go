package client

import (
	"context"
	"net/http"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/databases"
	"github.com/sylphiras/phoenix-panel/internal/hashids"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
)

func (h *Handler) hashids() *hashids.Hashids {
	h.hashidsOnce.Do(func() {
		h.hashidsEnc = hashids.New(h.Cfg.HashidsSalt, h.Cfg.HashidsLength, h.Cfg.HashidsAlphabet)
	})
	return h.hashidsEnc
}

// databaseItem is the client DatabaseTransformer.
func (h *Handler) databaseItem(ctx context.Context, r *http.Request, d *models.Database, withPassword bool) (api.Item, error) {
	var host models.DatabaseHost
	if err := h.DB.GetContext(ctx, &host, "SELECT * FROM database_hosts WHERE id = ?", d.DatabaseHostID); err != nil {
		return api.Item{}, err
	}
	hostAttrs := orderedmap.New()
	hostAttrs.Set("address", host.Host)
	hostAttrs.Set("port", host.Port)
	attrs := orderedmap.New()
	attrs.Set("id", h.hashids().Encode(uint64(d.ID)))
	attrs.Set("host", hostAttrs)
	attrs.Set("name", d.Database)
	attrs.Set("username", d.Username)
	attrs.Set("connections_from", d.Remote)
	attrs.Set("max_connections", d.MaxConnections)
	it := api.NewItem("server_database", attrs)
	if withPassword {
		if !srv(r).can(user(r), PermDatabasePassword) {
			it.With("password", api.Null{})
		} else {
			pw, err := h.Enc.DecryptString(d.Password)
			if err != nil {
				return api.Item{}, err
			}
			it.With("password", api.NewItem("database_password", map[string]string{"password": pw}))
		}
	}
	return it, nil
}

func (h *Handler) listDatabases(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermDatabaseRead); err != nil {
		return err
	}
	var dbs []models.Database
	if err := h.DB.SelectContext(r.Context(), &dbs, "SELECT * FROM `databases` WHERE server_id = ?", srv(r).Server.ID); err != nil {
		return err
	}
	withPassword := api.ParseIncludes(r.URL.Query().Get("include")).Has("password")
	list := api.List{}
	for i := range dbs {
		it, err := h.databaseItem(r.Context(), r, &dbs[i], withPassword)
		if err != nil {
			return err
		}
		list.Data = append(list.Data, it)
	}
	api.WriteJSON(w, http.StatusOK, list)
	return nil
}

func (h *Handler) storeDatabase(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermDatabaseCreate); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	sc := srv(r)
	unique := api.FuncRule{RuleName: "unique", Fn: func(ctx context.Context, _ string, value any) (string, error) {
		name, _ := value.(string)
		var n int
		// Pterodactyl's Rule::unique compares the column with both the raw
		// and the prefixed name, so it only matches when they are equal.
		if err := h.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM `databases` WHERE `database` = ? AND server_id = ? AND `database` = ?", name, sc.Server.ID, databases.UniqueName(name, sc.Server.ID)); err != nil {
			return "", err
		}
		if n > 0 {
			return "The database name you have selected is already in use by this server.", nil
		}
		return "", nil
	}}
	v := h.validator()
	if err := v.Validate(r.Context(), in, api.Rules{
		{Field: "database", Rules: "required|alpha_dash|min:3|max:48", Extra: []api.Rule{unique}},
		{Field: "remote", Rules: `required|string|regex:/^[\w\-\/.%:]+$/`},
	}); err != nil {
		return err
	}

	tx, err := h.DB.BeginTxx(r.Context(), nil)
	if err != nil {
		return err
	}
	var count int
	err = tx.GetContext(r.Context(), &count, "SELECT COUNT(*) FROM `databases` WHERE server_id = ? FOR UPDATE", sc.Server.ID)
	_ = tx.Rollback()
	if err != nil {
		return err
	}
	// PHP compares the count with a null limit as booleans, so a server
	// without a limit cannot create databases from the Client API.
	if sc.Server.DatabaseLimit == nil || count >= int(*sc.Server.DatabaseLimit) {
		return api.Display("DisplayException", "Cannot create additional databases on this server: limit has been reached.")
	}
	d, err := h.databases().Deploy(r.Context(), sc.Server, in.String("database"), in.String("remote"))
	if err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:database.create").Subject(models.MorphDatabase, uint64(d.ID)).Property("name", d.Database))
	it, err := h.databaseItem(r.Context(), r, d, true)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) rotateDatabasePassword(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermDatabaseUpdate); err != nil {
		return err
	}
	d := srv(r).Database
	if _, err := h.databases().RotatePassword(r.Context(), d); err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:database.rotate-password").Subject(models.MorphDatabase, uint64(d.ID)).Property("name", d.Database))
	var fresh models.Database
	if err := h.DB.GetContext(r.Context(), &fresh, "SELECT * FROM `databases` WHERE id = ?", d.ID); err != nil {
		return err
	}
	it, err := h.databaseItem(r.Context(), r, &fresh, true)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) deleteDatabase(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermDatabaseDelete); err != nil {
		return err
	}
	d := srv(r).Database
	if err := h.databases().Delete(r.Context(), d); err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:database.delete").Subject(models.MorphDatabase, uint64(d.ID)).Property("name", d.Database))
	api.NoContent(w)
	return nil
}

func (h *Handler) databases() *databases.Manager {
	if h.Databases != nil {
		return h.Databases
	}
	return &databases.Manager{DB: h.DB, Enc: h.Enc, Enabled: h.Cfg.ClientDatabasesEnabled, AllowRandom: h.Cfg.ClientDatabasesAllowRandom}
}
