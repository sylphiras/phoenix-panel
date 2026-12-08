package application

import (
	"net/http"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

func (h *Handler) listNests(w http.ResponseWriter, r *http.Request) error {
	if err := auth.Authorize(r, auth.ResourceNests, auth.Read); err != nil {
		return err
	}
	page, perPage := api.ParsePagination(r.URL.Query(), 50)
	lq := &api.ListQuery{Page: page, PerPage: perPage}
	t, inc := h.tc(r), includes(r)
	return paginate(w, r, h.DB, "nests", lq, func(n *models.Nest) (api.Item, error) { return t.nest(n, inc) })
}

func (h *Handler) viewNest(w http.ResponseWriter, r *http.Request) error {
	n, err := bind[models.Nest](r, h.DB, "nest", "SELECT * FROM nests WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceNests, auth.Read); err != nil {
		return err
	}
	it, err := h.tc(r).nest(n, includes(r))
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) listEggs(w http.ResponseWriter, r *http.Request) error {
	n, err := bind[models.Nest](r, h.DB, "nest", "SELECT * FROM nests WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceEggs, auth.Read); err != nil {
		return err
	}
	var eggs []models.Egg
	if err := h.DB.SelectContext(r.Context(), &eggs, "SELECT * FROM eggs WHERE nest_id = ?", n.ID); err != nil {
		return err
	}
	t, inc := h.tc(r), includes(r)
	list := api.List{}
	for i := range eggs {
		it, err := t.egg(&eggs[i], inc)
		if err != nil {
			return err
		}
		list.Data = append(list.Data, it)
	}
	api.WriteJSON(w, http.StatusOK, list)
	return nil
}

func (h *Handler) viewEgg(w http.ResponseWriter, r *http.Request) error {
	n, err := bind[models.Nest](r, h.DB, "nest", "SELECT * FROM nests WHERE id = ?")
	if err != nil {
		return err
	}
	e, err := bind[models.Egg](r, h.DB, "egg", "SELECT * FROM eggs WHERE id = ? AND nest_id = ?", n.ID)
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceEggs, auth.Read); err != nil {
		return err
	}
	it, err := h.tc(r).egg(e, includes(r))
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}
