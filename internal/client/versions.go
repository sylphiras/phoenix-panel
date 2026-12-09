package client

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/mcversions"
)

// The Minecraft version switcher is a Phoenix feature: these routes are
// new and change no Pterodactyl response.

func (h *Handler) versionRoutes(r chi.Router) {
	r.Get("/", h.w(h.versionInfo))
	r.With(resourceLimit("version", 3, 5*time.Minute)).Post("/", h.w(h.switchVersion))
	r.Get("/loaders/{loader}", h.w(h.listGameVersions))
	r.Get("/loaders/{loader}/{version}", h.w(h.listGameBuilds))
	r.Get("/changes/{change}", h.w(h.viewVersionChange))
}

// canSwitchVersion is what a switch touches: the startup jar and files.
func canSwitchVersion(r *http.Request) bool {
	sc, u := srv(r), user(r)
	return sc.can(u, PermStartupUpdate) && sc.can(u, PermFileCreate) && sc.can(u, PermFileDelete)
}

func (h *Handler) versionsEnabled(r *http.Request) error {
	if err := authorize(r, PermStartupRead); err != nil {
		return err
	}
	if h.Versions == nil || !h.Versions.Enabled(r.Context()) {
		return api.Forbidden("Switching Minecraft versions is turned off on this panel.")
	}
	return nil
}

func (h *Handler) versionInfo(w http.ResponseWriter, r *http.Request) error {
	if err := h.versionsEnabled(r); err != nil {
		return err
	}
	ctx := r.Context()
	sc := srv(r)
	s := sc.Server
	var reason *string
	jar, err := h.Versions.JarFile(ctx, s)
	if err != nil {
		e, ok := err.(*api.Error)
		if !ok {
			return err
		}
		reason = &e.Detail
	}
	current, err := h.Versions.Current(ctx, s.ID)
	if err != nil {
		return err
	}
	history, err := h.Versions.History(ctx, s.ID, 10)
	if err != nil {
		return err
	}
	var running *mcversions.Change
	if len(history) > 0 && history[0].Running() {
		running = &history[0]
	}
	for i := range history {
		if !history[i].Running() && (history[i].Status == mcversions.StatusBackup || history[i].Status == mcversions.StatusInstalling) {
			history[i].Status = mcversions.StatusFailed
		}
	}
	used := 0
	if h.Backups != nil {
		if used, err = h.Backups.NonFailedCount(ctx, s.ID); err != nil {
			return err
		}
	}
	u := user(r)
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"supported":        reason == nil,
		"reason":           reason,
		"jar_file":         jar,
		"loaders":          mcversions.Loaders,
		"current":          current,
		"running":          running,
		"history":          history,
		"can_switch":       canSwitchVersion(r),
		"can_backup":       sc.can(u, PermBackupCreate),
		"can_change_image": sc.can(u, PermStartupDockerImg),
		"backups":          map[string]any{"limit": s.BackupLimit, "used": used},
		"image":            s.Image,
	}})
	return nil
}

func loaderParam(r *http.Request) (mcversions.Loader, error) {
	l, ok := mcversions.LoaderByID(chi.URLParam(r, "loader"))
	if !ok {
		return l, api.ErrNotFound
	}
	return l, nil
}

func (h *Handler) listGameVersions(w http.ResponseWriter, r *http.Request) error {
	if err := h.versionsEnabled(r); err != nil {
		return err
	}
	loader, err := loaderParam(r)
	if err != nil {
		return err
	}
	list, err := h.Versions.Catalog.Versions(r.Context(), loader.ID)
	if err != nil {
		return err
	}
	type version struct {
		ID          string `json:"id"`
		Type        string `json:"type"`
		Supported   bool   `json:"supported"`
		Java        int    `json:"java"`
		Builds      int    `json:"builds"`
		Created     string `json:"created"`
		LatestID    uint64 `json:"latest_build_id"`
		LatestBuild string `json:"latest_build"`
	}
	out := make([]version, 0, len(list))
	for _, v := range list {
		out = append(out, version{v.ID, v.Type, v.Supported, v.Java, v.Builds, v.Created, v.Latest.ID, v.Latest.Name})
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
	return nil
}

func (h *Handler) listGameBuilds(w http.ResponseWriter, r *http.Request) error {
	if err := h.versionsEnabled(r); err != nil {
		return err
	}
	loader, err := loaderParam(r)
	if err != nil {
		return err
	}
	list, err := h.Versions.Catalog.Builds(r.Context(), loader.ID, chi.URLParam(r, "version"))
	if err != nil {
		return err
	}
	type build struct {
		ID           uint64 `json:"id"`
		Name         string `json:"name"`
		Experimental bool   `json:"experimental"`
		Created      string `json:"created"`
	}
	out := make([]build, 0, min(len(list), 100))
	for i, b := range list {
		if i == 100 {
			break
		}
		out = append(out, build{b.ID, b.Name, b.Experimental, b.Created})
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
	return nil
}

func (h *Handler) viewVersionChange(w http.ResponseWriter, r *http.Request) error {
	if err := h.versionsEnabled(r); err != nil {
		return err
	}
	id, err := strconv.ParseUint(chi.URLParam(r, "change"), 10, 64)
	if err != nil {
		return api.ErrNotFound
	}
	c, err := h.Versions.Get(r.Context(), srv(r).Server.ID, id)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": c})
	return nil
}

func (h *Handler) switchVersion(w http.ResponseWriter, r *http.Request) error {
	if err := h.versionsEnabled(r); err != nil {
		return err
	}
	if !canSwitchVersion(r) {
		return api.ErrUnauthorized
	}
	sc := srv(r)
	if err := stateConflict(sc); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	rules := api.Rules{
		{Field: "loader", Rules: "required|string|max:32"},
		{Field: "version", Rules: "required|string|max:64"},
		{Field: "build_id", Rules: "nullable|integer|min:0"},
		{Field: "backup", Rules: "sometimes|boolean"},
	}
	if err := h.validator().Validate(r.Context(), in, rules); err != nil {
		return err
	}
	backup := in.Bool("backup")
	u := user(r)
	if backup && !sc.can(u, PermBackupCreate) {
		return api.ErrUnauthorized
	}
	started, err := h.Versions.Start(r.Context(), sc.Server, sc.Node, mcversions.Request{
		Loader: in.String("loader"), Version: in.String("version"), BuildID: uint64(max(in.Int("build_id"), 0)),
		Backup: backup, ChangeImage: sc.can(u, PermStartupDockerImg), UserID: u.ID,
	})
	if err != nil {
		return err
	}
	c := started.Change
	h.log(r, serverEvent(r, "server:version.switch").Property("loader", c.Loader).Property("version", c.Version).Property("build", c.BuildName))
	api.WriteJSON(w, http.StatusAccepted, map[string]any{"data": started})
	return nil
}
