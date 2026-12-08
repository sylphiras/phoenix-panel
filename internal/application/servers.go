package application

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/servers"
)

const imageRule = `required|string|max:191|regex:/^~?[\w\.\/\-:@ ]*$/`

func (h *Handler) svc() *servers.Service {
	return &servers.Service{DB: h.DB, Wings: h.Wings, Databases: h.Databases, Log: h.Log}
}

func (h *Handler) bindServer(r *http.Request) (*models.Server, error) {
	return bind[models.Server](r, h.DB, "server", "SELECT * FROM servers WHERE id = ?")
}

func (h *Handler) respondServer(w http.ResponseWriter, r *http.Request, s *models.Server, status int) error {
	it, err := h.tc(r).server(s, includes(r))
	if err != nil {
		return err
	}
	api.WriteJSON(w, status, it)
	return nil
}

func (h *Handler) listServers(w http.ResponseWriter, r *http.Request) error {
	if err := auth.Authorize(r, auth.ResourceServers, auth.Read); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := h.validator().Validate(r.Context(), in, api.Rules{{Field: "search", Rules: "string|max:100"}}); err != nil {
		return err
	}
	lq, err := api.ParseListQuery(r, api.ListOptions{
		Filters: []api.Filter{{Name: "uuid"}, {Name: "uuidShort"}, {Name: "name"}, {Name: "description"}, {Name: "image"}, {Name: "external_id"}},
		Sorts:   []api.Sort{{Name: "id"}, {Name: "uuid"}}, DefaultPerPage: 50, Table: "servers",
	})
	if err != nil {
		return err
	}
	t, inc := h.tc(r), includes(r)
	return paginate(w, r, h.DB, "servers", lq, func(s *models.Server) (api.Item, error) { return t.server(s, inc) })
}

func (h *Handler) viewServer(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServers, auth.Read); err != nil {
		return err
	}
	return h.respondServer(w, r, s, http.StatusOK)
}

func (h *Handler) viewExternalServer(w http.ResponseWriter, r *http.Request) error {
	if err := auth.Authorize(r, auth.ResourceServers, auth.Read); err != nil {
		return err
	}
	var s models.Server
	err := h.DB.GetContext(r.Context(), &s, "SELECT * FROM servers WHERE external_id = ? LIMIT 1", chi.URLParam(r, "external_id"))
	if errors.Is(err, sql.ErrNoRows) {
		return api.ErrNotFound
	}
	if err != nil {
		return err
	}
	return h.respondServer(w, r, &s, http.StatusOK)
}

func uint32Ptr(v *int64) *uint32 {
	if v == nil {
		return nil
	}
	u := uint32(*v)
	return &u
}

func intOrNil(in api.Input, path string) *int64 {
	v, ok := in.Get(path)
	if !ok || v == nil {
		return nil
	}
	i := api.Input{"v": v}.Int("v")
	return &i
}

func boolOrNil(in api.Input, path string) *bool {
	v, ok := in.Get(path)
	if !ok || v == nil {
		return nil
	}
	b := api.Input{"v": v}.Bool("v")
	return &b
}

func strOrNil(in api.Input, path string) *string {
	v, ok := in.Get(path)
	if !ok || v == nil {
		return nil
	}
	s := api.Input{"v": v}.String("v")
	return &s
}

func intList(in api.Input, path string) []int64 {
	v, _ := in.Get(path)
	arr, _ := v.([]any)
	out := make([]int64, 0, len(arr))
	for _, x := range arr {
		out = append(out, api.Input{"v": x}.Int("v"))
	}
	return out
}

func (h *Handler) storeServer(w http.ResponseWriter, r *http.Request) error {
	if err := auth.Authorize(r, auth.ResourceServers, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	rules := api.Rules{
		{Field: "external_id", Rules: "sometimes|nullable|string|between:1,191|unique:servers,external_id"},
		{Field: "name", Rules: "required|string|min:1|max:191"},
		{Field: "description", Rules: "nullable|string"},
		{Field: "user", Rules: "required|integer|exists:users,id"},
		{Field: "egg", Rules: "required|exists:eggs,id"},
		{Field: "docker_image", Rules: imageRule},
		{Field: "startup", Rules: "required|string"},
		{Field: "environment", Rules: "present|array"},
		{Field: "skip_scripts", Rules: "sometimes|boolean"},
		{Field: "oom_disabled", Rules: "sometimes|boolean"},
		{Field: "limits", Rules: "required|array"},
		{Field: "limits.memory", Rules: "required|numeric|min:0"},
		{Field: "limits.swap", Rules: "required|numeric|min:-1"},
		{Field: "limits.disk", Rules: "required|numeric|min:0"},
		{Field: "limits.io", Rules: "required|numeric|between:10,1000"},
		{Field: "limits.threads", Rules: "nullable|regex:/^[0-9-,]+$/"},
		{Field: "limits.cpu", Rules: "required|numeric|min:0"},
		{Field: "feature_limits", Rules: "required|array"},
		{Field: "feature_limits.databases", Rules: "present|nullable|integer|min:0"},
		{Field: "feature_limits.allocations", Rules: "sometimes|nullable|integer|min:0"},
		{Field: "feature_limits.backups", Rules: "present|nullable|integer|min:0"},
	}
	// withValidator(): allocation rules apply without "deploy", and
	// deploy.locations/port_range must be present with it.
	deploying := phpTruthy(in["deploy"])
	allocRules, locRules, portRules := "", "array", "array"
	var allocExtra []api.Rule
	if deploying {
		locRules, portRules = "array|present", "array|present"
	} else {
		allocRules = "required|integer|bail"
		allocExtra = []api.Rule{unassignedAllocation{h}}
	}
	rules = append(rules,
		api.FieldRules{Field: "allocation.default", Rules: allocRules, Extra: allocExtra},
		api.FieldRules{Field: "allocation.additional.*", Rules: map[bool]string{true: "", false: "integer"}[deploying], Extra: allocExtra},
		api.FieldRules{Field: "deploy", Rules: "sometimes|required|array"},
		api.FieldRules{Field: "deploy.locations", Rules: locRules},
		api.FieldRules{Field: "deploy.locations.*", Rules: "integer|min:1"},
		api.FieldRules{Field: "deploy.dedicated_ip", Rules: "required_with:deploy,boolean"},
		api.FieldRules{Field: "deploy.port_range", Rules: portRules},
		api.FieldRules{Field: "deploy.port_range.*", Rules: "string"},
		api.FieldRules{Field: "start_on_completion", Rules: "sometimes|boolean"},
	)
	if err := h.validator().Validate(r.Context(), in, rules); err != nil {
		return err
	}
	env, _ := in["environment"].(map[string]any)
	if env == nil {
		env = map[string]any{}
	}
	ci := &servers.CreateInput{
		ExternalID: strOrNil(in, "external_id"), Name: in.String("name"), Description: strOrNil(in, "description"),
		OwnerID: uint32(in.Int("user")), EggID: uint32(in.Int("egg")), Image: in.String("docker_image"),
		Startup: in.String("startup"), Environment: env,
		Memory: *intOrNil(in, "limits.memory"), Swap: *intOrNil(in, "limits.swap"), Disk: *intOrNil(in, "limits.disk"),
		IO: *intOrNil(in, "limits.io"), CPU: *intOrNil(in, "limits.cpu"), Threads: strOrNil(in, "limits.threads"),
		SkipScripts: boolOrNil(in, "skip_scripts"), OOMDisabled: boolOrNil(in, "oom_disabled"),
		StartOnCompletion: in.Bool("start_on_completion"),
		DatabaseLimit:     intOrNil(in, "feature_limits.databases"),
		AllocationLimit:   intOrNil(in, "feature_limits.allocations"),
		BackupLimit:       intOrNil(in, "feature_limits.backups"),
	}
	if a := intOrNil(in, "allocation.default"); a != nil {
		ci.AllocationID = uint32(*a)
	}
	for _, a := range intList(in, "allocation.additional") {
		ci.AllocationAdditional = append(ci.AllocationAdditional, uint32(a))
	}
	var deploy *servers.Deployment
	if d, ok := in["deploy"]; ok && d != nil {
		deploy = &servers.Deployment{Locations: intList(in, "deploy.locations")}
		if b := boolOrNil(in, "deploy.dedicated_ip"); b != nil {
			deploy.Dedicated = *b
		}
		v, _ := in.Get("deploy.port_range")
		if arr, ok := v.([]any); ok {
			for _, p := range arr {
				deploy.Ports = append(deploy.Ports, api.Input{"v": p}.String("v"))
			}
		}
	}
	if deploy == nil && ci.AllocationID == 0 {
		return fmt.Errorf("expected a non-empty allocation_id in server creation data")
	}
	s, err := h.svc().Create(r.Context(), ci, deploy)
	if err != nil {
		return err
	}
	return h.respondServer(w, r, s, http.StatusCreated)
}

func (h *Handler) updateServerDetails(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServers, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	v := h.validator()
	v.Attributes = map[string]string{"user": "User ID", "name": "Server Name"}
	if err := v.Validate(r.Context(), in, api.Rules{
		{Field: "external_id", Rules: fmt.Sprintf("sometimes|nullable|string|between:1,191|unique:servers,external_id,%d,id", s.ID)},
		{Field: "name", Rules: "required|string|min:1|max:191"},
		{Field: "user", Rules: "required|integer|exists:users,id"},
		{Field: "description", Rules: "nullable|string"},
	}); err != nil {
		return err
	}
	updated, err := h.svc().UpdateDetails(r.Context(), s, in.StringPtr("external_id"), uint32(in.Int("user")), in.String("name"), in.StringPtr("description"))
	if err != nil {
		return err
	}
	return h.respondServer(w, r, updated, http.StatusOK)
}

func (h *Handler) updateServerBuild(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServers, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	v := h.validator()
	v.Attributes = map[string]string{
		"add_allocations": "allocations to add", "remove_allocations": "allocations to remove",
		"feature_limits.databases": "Database Limit", "feature_limits.allocations": "Allocation Limit", "feature_limits.backups": "Backup Limit",
	}
	for k, a := range map[string]string{"add_allocations": "allocation to add", "remove_allocations": "allocation to remove"} {
		for i := range intList(in, k) {
			v.Attributes[fmt.Sprintf("%s.%d", k, i)] = a
		}
	}
	rules := api.Rules{
		{Field: "allocation", Rules: fmt.Sprintf("required|bail|unique:servers,allocation_id,%d,id|exists:allocations,id", s.ID)},
		{Field: "oom_disabled", Rules: "sometimes|boolean"},
		{Field: "limits", Rules: "sometimes|array"},
		{Field: "limits.memory", Rules: "required_with:limits|numeric|min:0"},
		{Field: "limits.swap", Rules: "required_with:limits|numeric|min:-1"},
		{Field: "limits.io", Rules: "required_with:limits|numeric|between:10,1000"},
		{Field: "limits.cpu", Rules: "required_with:limits|numeric|min:0"},
		{Field: "limits.threads", Rules: "nullable|regex:/^[0-9-,]+$/"},
		{Field: "limits.disk", Rules: "required_with:limits|numeric|min:0"},
		{Field: "memory", Rules: "required_without:limits|numeric|min:0"},
		{Field: "swap", Rules: "required_without:limits|numeric|min:-1"},
		{Field: "io", Rules: "required_without:limits|numeric|between:10,1000"},
		{Field: "cpu", Rules: "required_without:limits|numeric|min:0"},
		{Field: "threads", Rules: "nullable|regex:/^[0-9-,]+$/"},
		{Field: "disk", Rules: "required_without:limits|numeric|min:0"},
		{Field: "add_allocations", Rules: "bail|array"},
		{Field: "add_allocations.*", Rules: "integer"},
		{Field: "remove_allocations", Rules: "bail|array"},
		{Field: "remove_allocations.*", Rules: "integer"},
		{Field: "feature_limits", Rules: "required|array"},
		{Field: "feature_limits.databases", Rules: "present|nullable|integer|min:0"},
		{Field: "feature_limits.allocations", Rules: "sometimes|nullable|integer|min:0"},
		{Field: "feature_limits.backups", Rules: "present|nullable|integer|min:0"},
	}
	if err := v.Validate(r.Context(), in, rules); err != nil {
		return err
	}
	values := map[string]any{"allocation_id": in.Int("allocation")}
	for _, k := range []string{"memory", "swap", "io", "cpu", "disk"} {
		if p := intOrNil(in, k); p != nil {
			values[k] = *p
		}
	}
	if in.Has("threads") {
		values["threads"] = in.StringPtr("threads")
	}
	if in.Has("oom_disabled") {
		values["oom_disabled"] = in.Bool("oom_disabled")
	}
	if lim, ok := in["limits"].(map[string]any); ok && len(lim) > 0 {
		li := api.Input(lim)
		for _, k := range []string{"memory", "swap", "io", "cpu", "disk"} {
			if li.Has(k) {
				values[k] = li.Int(k)
			}
		}
		if li.Has("threads") {
			values["threads"] = li.StringPtr("threads")
		}
	}
	_, hasDB := in.Get("feature_limits.databases")
	_, hasAlloc := in.Get("feature_limits.allocations")
	_, hasBackup := in.Get("feature_limits.backups")
	updated, err := h.svc().UpdateBuild(r.Context(), s, &servers.BuildInput{
		Values: values, AddAllocations: intList(in, "add_allocations"), RemoveAllocations: intList(in, "remove_allocations"),
		DatabaseLimit: intOrNil(in, "feature_limits.databases"), HasDatabaseLimit: hasDB,
		AllocationLimit: intOrNil(in, "feature_limits.allocations"), HasAllocLimit: hasAlloc,
		BackupLimit: intOrNil(in, "feature_limits.backups"), HasBackupLimit: hasBackup,
	})
	if err != nil {
		return err
	}
	return h.respondServer(w, r, updated, http.StatusOK)
}

func (h *Handler) updateServerStartup(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServers, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := h.validator().Validate(r.Context(), in, api.Rules{
		{Field: "startup", Rules: "required|string"},
		{Field: "environment", Rules: "present|array"},
		{Field: "egg", Rules: "required|exists:eggs,id"},
		{Field: "image", Rules: imageRule},
		{Field: "skip_scripts", Rules: "present|boolean"},
	}); err != nil {
		return err
	}
	env, _ := in["environment"].(map[string]any)
	updated, err := h.svc().UpdateStartup(r.Context(), s, &servers.StartupInput{
		Environment: env, EggID: intOrNil(in, "egg"), Startup: strOrNil(in, "startup"), Image: strOrNil(in, "image"),
		SkipScripts: boolOrNil(in, "skip_scripts"), HasSkip: in.Has("skip_scripts"),
	}, true)
	if err != nil {
		return err
	}
	return h.respondServer(w, r, updated, http.StatusOK)
}

func (h *Handler) suspendServer(w http.ResponseWriter, r *http.Request) error {
	return h.toggleSuspension(w, r, true)
}

func (h *Handler) unsuspendServer(w http.ResponseWriter, r *http.Request) error {
	return h.toggleSuspension(w, r, false)
}

func (h *Handler) toggleSuspension(w http.ResponseWriter, r *http.Request, suspend bool) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServers, auth.Write); err != nil {
		return err
	}
	if err := h.svc().ToggleSuspension(r.Context(), s, suspend); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

func (h *Handler) reinstallServer(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServers, auth.Write); err != nil {
		return err
	}
	if err := h.svc().Reinstall(r.Context(), s); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

func (h *Handler) deleteServer(w http.ResponseWriter, r *http.Request) error {
	s, err := h.bindServer(r)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceServers, auth.Write); err != nil {
		return err
	}
	if err := h.svc().Delete(r.Context(), s, chi.URLParam(r, "force") == "force"); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}
