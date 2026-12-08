package client

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/splits"
)

// Server splitting is a Phoenix feature: these routes are new and change
// no Pterodactyl response.

func (h *Handler) splitService() *splits.Service {
	return &splits.Service{DB: h.DB, Settings: h.Settings, Servers: h.serverService()}
}

// splitOwner allows the server owner and root admins; subusers cannot
// split a server they do not own.
func splitOwner(r *http.Request) error {
	sc, u := srv(r), user(r)
	if u.RootAdmin || sc.Server.OwnerID == u.ID {
		return nil
	}
	return api.Forbidden("Only the owner of this server can split it.")
}

func (h *Handler) listSplits(w http.ResponseWriter, r *http.Request) error {
	if err := splitOwner(r); err != nil {
		return err
	}
	ctx := r.Context()
	svc := h.splitService()
	s := srv(r).Server
	l := svc.Limits(ctx)
	children, err := svc.Children(ctx, s.ID)
	if err != nil {
		return err
	}
	parent, err := svc.Parent(ctx, s.ID)
	if err != nil {
		return err
	}
	avail, err := svc.AvailableFor(ctx, s, l)
	if err != nil {
		return err
	}
	var eggs []struct {
		ID   uint32 `db:"id" json:"id"`
		Name string `db:"name" json:"name"`
	}
	if err := h.DB.SelectContext(ctx, &eggs, "SELECT id, name FROM eggs WHERE nest_id = ? ORDER BY name", s.NestID); err != nil {
		return err
	}
	var reason *string
	if err := svc.Check(ctx, s, l); err != nil {
		e, ok := err.(*api.Error)
		if !ok {
			return err
		}
		reason = &e.Detail
	}
	var parentInfo any
	if parent != nil {
		parentInfo = map[string]any{"identifier": parent.UUIDShort, "uuid": parent.UUID, "name": parent.Name}
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"limits":      l,
		"can_split":   reason == nil,
		"reason":      reason,
		"parent":      parentInfo,
		"children":    children,
		"available":   avail,
		"current_egg": s.EggID,
		"eggs":        eggs,
		"server":      map[string]any{"memory": s.Memory, "disk": s.Disk, "cpu": s.CPU, "database_limit": s.DatabaseLimit, "backup_limit": s.BackupLimit},
	}})
	return nil
}

func (h *Handler) storeSplit(w http.ResponseWriter, r *http.Request) error {
	if err := splitOwner(r); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	rules := api.Rules{
		{Field: "name", Rules: "required|string|min:1|max:191"},
		{Field: "egg_id", Rules: "nullable|integer|min:1"},
		{Field: "memory", Rules: "required|integer|min:1"},
		{Field: "disk", Rules: "required|integer|min:1"},
		{Field: "cpu", Rules: "required|integer|min:0"},
		{Field: "databases", Rules: "nullable|integer|min:0"},
		{Field: "backups", Rules: "nullable|integer|min:0"},
	}
	if err := h.validator().Validate(r.Context(), in, rules); err != nil {
		return err
	}
	num := in.Int
	sc := srv(r)
	child, err := h.splitService().Create(r.Context(), sc.Server, splits.Request{
		Name: in.String("name"), EggID: uint32(num("egg_id")),
		Memory: num("memory"), Disk: num("disk"), CPU: num("cpu"),
		Databases: num("databases"), Backups: num("backups"),
	})
	if err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:split.create").Property("name", child.Name).Property("identifier", child.UUIDShort))
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"identifier": child.UUIDShort, "uuid": child.UUID, "name": child.Name}})
	return nil
}

func (h *Handler) deleteSplit(w http.ResponseWriter, r *http.Request) error {
	if err := splitOwner(r); err != nil {
		return err
	}
	child, err := h.splitService().Remove(r.Context(), srv(r).Server, chi.URLParam(r, "split"))
	if err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:split.delete").Property("name", child.Name))
	api.NoContent(w)
	return nil
}
