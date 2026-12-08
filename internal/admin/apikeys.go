package admin

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

// keyResources is AdminAcl::getResourceList, sorted as the create page shows it.
var keyResources = []string{
	auth.ResourceAllocations, auth.ResourceDatabaseHosts, auth.ResourceEggs, auth.ResourceLocations,
	auth.ResourceNests, auth.ResourceNodes, auth.ResourceServerDatabases, auth.ResourceServers, auth.ResourceUsers,
}

type keyRow struct {
	models.APIKey
	Owner string `db:"owner" json:"owner"`
}

// listKeys is ApiController::index: every application key.
func (h *Handler) listKeys(w http.ResponseWriter, r *http.Request) error {
	rows := []keyRow{}
	if err := h.DB.SelectContext(r.Context(), &rows, "SELECT api_keys.*, users.username AS owner FROM api_keys JOIN users ON users.id = api_keys.user_id WHERE key_type = ? ORDER BY api_keys.id", models.APIKeyTypeApplication); err != nil {
		return err
	}
	data(w, map[string]any{"keys": rows, "resources": keyResources})
	return nil
}

// storeKey is ApiController::store (KeyCreationService for application
// keys). The secret is returned once.
func (h *Handler) storeKey(w http.ResponseWriter, r *http.Request) error {
	rules := api.Rules{{Field: "memo", Rules: "required|nullable|string|max:500"}}
	for _, res := range keyResources {
		rules = append(rules, api.FieldRules{Field: "r_" + res, Rules: "integer|min:0|max:3"})
	}
	in, err := h.validate(r, rules, map[string]string{"memo": "Description"})
	if err != nil {
		return err
	}
	identifier := "ptla_" + hash.RandomString(16-len("ptla_"))
	plain := hash.RandomString(32)
	enc, err := h.Enc.EncryptString(plain)
	if err != nil {
		return err
	}
	now := time.Now()
	vals := map[string]any{
		"user_id": auth.FromContext(r.Context()).User.ID, "key_type": models.APIKeyTypeApplication,
		"identifier": identifier, "token": enc, "memo": in.StringPtr("memo"), "created_at": now, "updated_at": now,
	}
	for _, res := range keyResources {
		vals["r_"+res] = in.Int("r_" + res)
	}
	q, args := insertSQL("api_keys", vals)
	if _, err := h.DB.ExecContext(r.Context(), q, args...); err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": map[string]any{"identifier": identifier, "secret_token": identifier + plain}})
	return nil
}

// deleteKey is ApiController::delete.
func (h *Handler) deleteKey(w http.ResponseWriter, r *http.Request) error {
	if _, err := h.DB.ExecContext(r.Context(), "DELETE FROM api_keys WHERE key_type = ? AND identifier = ?",
		models.APIKeyTypeApplication, chi.URLParam(r, "identifier")); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}
