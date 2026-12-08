package application

import (
	"net/http"
	"strconv"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/nodes"
)

func (h *Handler) listAllocations(w http.ResponseWriter, r *http.Request) error {
	n, err := bind[models.Node](r, h.DB, "node", "SELECT * FROM nodes WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceAllocations, auth.Read); err != nil {
		return err
	}
	lq, err := api.ParseListQuery(r, api.ListOptions{
		Filters: []api.Filter{
			{Name: "ip", Kind: api.FilterExact},
			{Name: "port", Kind: api.FilterExact},
			{Name: "ip_alias"},
			{Name: "server_id", Kind: api.FilterCallback, Callback: func(v string) (string, []any) {
				if v == "" || v == "true" || v == "false" || !isDigits(v) {
					return "`allocations`.`server_id` IS NULL", nil
				}
				return "`allocations`.`server_id` = ?", []any{v}
			}},
		},
		DefaultPerPage: 50, Table: "allocations",
	})
	if err != nil {
		return err
	}
	lq.Where = append([]string{"`allocations`.`node_id` = ?"}, lq.Where...)
	lq.Args = append([]any{n.ID}, lq.Args...)
	t, inc := h.tc(r), includes(r)
	return paginate(w, r, h.DB, "allocations", lq, func(a *models.Allocation) (api.Item, error) { return t.allocation(a, inc) })
}

func isDigits(s string) bool {
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

func (h *Handler) storeAllocations(w http.ResponseWriter, r *http.Request) error {
	n, err := bind[models.Node](r, h.DB, "node", "SELECT * FROM nodes WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceAllocations, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	rules := api.Rules{
		{Field: "ip", Rules: "required|string"},
		{Field: "alias", Rules: "sometimes|nullable|string|max:191"},
		{Field: "ports", Rules: "required|array"},
		{Field: "ports.*", Rules: "string"},
	}
	if err := h.validator().Validate(r.Context(), in, rules); err != nil {
		return err
	}
	var ports []string
	for _, p := range in["ports"].([]any) {
		s, _ := p.(string)
		ports = append(ports, s)
	}
	if err := nodes.AssignAllocations(r.Context(), h.DB, n.ID, in.String("ip"), ports, in.StringPtr("alias")); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

func (h *Handler) deleteAllocation(w http.ResponseWriter, r *http.Request) error {
	n, err := bind[models.Node](r, h.DB, "node", "SELECT * FROM nodes WHERE id = ?")
	if err != nil {
		return err
	}
	a, err := bind[models.Allocation](r, h.DB, "allocation", "SELECT * FROM allocations WHERE id = ? AND node_id = ?", n.ID)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceAllocations, auth.Write); err != nil {
		return err
	}
	if a.ServerID != nil {
		return api.Display("ServerUsingAllocationException", "A server is currently assigned to this allocation. An allocation can only be deleted if no server is currently assigned.")
	}
	if _, err := h.DB.ExecContext(r.Context(), "DELETE FROM allocations WHERE id = ?", a.ID); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}
