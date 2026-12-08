package application

import (
	"fmt"
	"net/http"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

var locationAttributes = map[string]string{"long": "Location Description", "short": "Location Identifier"}

func locationRules(ignore *uint32) api.Rules {
	unique := "unique:locations,short"
	if ignore != nil {
		unique = fmt.Sprintf("unique:locations,short,%d,id", *ignore)
	}
	return api.Rules{
		{Field: "short", Rules: "required|string|between:1,60|" + unique},
		{Field: "long", Rules: "string|nullable|between:1,191"},
	}
}

func (h *Handler) listLocations(w http.ResponseWriter, r *http.Request) error {
	if err := auth.Authorize(r, auth.ResourceLocations, auth.Read); err != nil {
		return err
	}
	lq, err := api.ParseListQuery(r, api.ListOptions{
		Filters: []api.Filter{{Name: "short"}, {Name: "long"}},
		Sorts:   []api.Sort{{Name: "id"}}, DefaultPerPage: 50, Table: "locations",
	})
	if err != nil {
		return err
	}
	t, inc := h.tc(r), includes(r)
	return paginate(w, r, h.DB, "locations", lq, func(l *models.Location) (api.Item, error) { return t.location(l, inc) })
}

func (h *Handler) viewLocation(w http.ResponseWriter, r *http.Request) error {
	l, err := bind[models.Location](r, h.DB, "location", "SELECT * FROM locations WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceLocations, auth.Read); err != nil {
		return err
	}
	it, err := h.tc(r).location(l, includes(r))
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) storeLocation(w http.ResponseWriter, r *http.Request) error {
	if err := auth.Authorize(r, auth.ResourceLocations, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	rules := locationRules(nil)
	v := h.validator()
	v.Attributes = locationAttributes
	if err := v.Validate(r.Context(), in, rules); err != nil {
		return err
	}
	data := api.Validated(in, rules)
	now := time.Now()
	res, err := h.DB.ExecContext(r.Context(), "INSERT INTO locations (short, `long`, created_at, updated_at) VALUES (?, ?, ?, ?)",
		data.String("short"), data.StringPtr("long"), now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	var l models.Location
	if err := h.DB.GetContext(r.Context(), &l, "SELECT * FROM locations WHERE id = ?", id); err != nil {
		return err
	}
	it, err := h.tc(r).location(&l, includes(r))
	if err != nil {
		return err
	}
	return created(w, r, it, fmt.Sprintf("/locations/%d", l.ID))
}

func (h *Handler) updateLocation(w http.ResponseWriter, r *http.Request) error {
	l, err := bind[models.Location](r, h.DB, "location", "SELECT * FROM locations WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceLocations, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	rules := locationRules(&l.ID)
	v := h.validator()
	v.Attributes = locationAttributes
	if err := v.Validate(r.Context(), in, rules); err != nil {
		return err
	}
	data := api.Validated(in, rules)
	sets, args := []string{}, []any{}
	if data.Has("short") {
		sets, args = append(sets, "short = ?"), append(args, data.String("short"))
	}
	if data.Has("long") {
		sets, args = append(sets, "`long` = ?"), append(args, data.StringPtr("long"))
	}
	sets, args = append(sets, "updated_at = ?"), append(args, time.Now(), l.ID)
	if _, err := h.DB.ExecContext(r.Context(), "UPDATE locations SET "+join(sets)+" WHERE id = ?", args...); err != nil {
		return err
	}
	if err := h.DB.GetContext(r.Context(), l, "SELECT * FROM locations WHERE id = ?", l.ID); err != nil {
		return err
	}
	it, err := h.tc(r).location(l, includes(r))
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) deleteLocation(w http.ResponseWriter, r *http.Request) error {
	l, err := bind[models.Location](r, h.DB, "location", "SELECT * FROM locations WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceLocations, auth.Write); err != nil {
		return err
	}
	var n int
	if err := h.DB.GetContext(r.Context(), &n, "SELECT COUNT(*) FROM nodes WHERE location_id = ?", l.ID); err != nil {
		return err
	}
	if n > 0 {
		return api.Display("HasActiveNodesException", "Cannot delete a location that has active nodes attached to it.")
	}
	if _, err := h.DB.ExecContext(r.Context(), "DELETE FROM locations WHERE id = ?", l.ID); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}
