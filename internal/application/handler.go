// Package application implements Pterodactyl's Application API
// (/api/application), with the same routes, permissions, validation rules,
// error messages and response bodies.
package application

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/activity"
	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/config"
	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/databases"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

// Handler serves the Application API.
type Handler struct {
	DB        *sqlx.DB
	Enc       *laravel.Encrypter
	Log       *slog.Logger
	Activity  *activity.Logger
	Cfg       *config.Config
	Wings     *wings.Client
	Databases *databases.Manager
	// Notify sends account e-mails; nil disables them.
	Notify Notifier
}

// Notifier sends the e-mails Pterodactyl sends from API actions.
type Notifier interface {
	AccountCreated(ctx context.Context, userID uint32, resetToken *string) error
}

// Routes registers the routes of routes/api-application.php.
func (h *Handler) Routes(r chi.Router) {
	w := func(f api.HandlerFunc) http.HandlerFunc { return api.Wrap(h.Log, f) }

	r.Route("/users", func(r chi.Router) {
		r.Get("/", w(h.listUsers))
		r.Get("/{user}", w(h.viewUser))
		r.Get("/external/{external_id}", w(h.viewExternalUser))
		r.Post("/", w(h.storeUser))
		r.Patch("/{user}", w(h.updateUser))
		r.Delete("/{user}", w(h.deleteUser))
	})
	r.Route("/nodes", func(r chi.Router) {
		r.Get("/", w(h.listNodes))
		r.Get("/deployable", w(h.deployableNodes))
		r.Get("/{node}", w(h.viewNode))
		r.Get("/{node}/configuration", w(h.nodeConfiguration))
		r.Post("/", w(h.storeNode))
		r.Patch("/{node}", w(h.updateNode))
		r.Delete("/{node}", w(h.deleteNode))
		r.Get("/{node}/allocations", w(h.listAllocations))
		r.Post("/{node}/allocations", w(h.storeAllocations))
		r.Delete("/{node}/allocations/{allocation}", w(h.deleteAllocation))
	})
	r.Route("/locations", func(r chi.Router) {
		r.Get("/", w(h.listLocations))
		r.Get("/{location}", w(h.viewLocation))
		r.Post("/", w(h.storeLocation))
		r.Patch("/{location}", w(h.updateLocation))
		r.Delete("/{location}", w(h.deleteLocation))
	})
	r.Route("/servers", func(r chi.Router) {
		r.Get("/", w(h.listServers))
		r.Get("/{server}", w(h.viewServer))
		r.Get("/external/{external_id}", w(h.viewExternalServer))
		r.Patch("/{server}/details", w(h.updateServerDetails))
		r.Patch("/{server}/build", w(h.updateServerBuild))
		r.Patch("/{server}/startup", w(h.updateServerStartup))
		r.Post("/", w(h.storeServer))
		r.Post("/{server}/suspend", w(h.suspendServer))
		r.Post("/{server}/unsuspend", w(h.unsuspendServer))
		r.Post("/{server}/reinstall", w(h.reinstallServer))
		r.Delete("/{server}", w(h.deleteServer))
		r.Delete("/{server}/{force}", w(h.deleteServer))
		r.Get("/{server}/databases", w(h.listServerDatabases))
		r.Get("/{server}/databases/{database}", w(h.viewServerDatabase))
		r.Post("/{server}/databases", w(h.storeServerDatabase))
		r.Post("/{server}/databases/{database}/reset-password", w(h.resetServerDatabasePassword))
		r.Delete("/{server}/databases/{database}", w(h.deleteServerDatabase))
	})
	r.Route("/nests", func(r chi.Router) {
		r.Get("/", w(h.listNests))
		r.Get("/{nest}", w(h.viewNest))
		r.Get("/{nest}/eggs", w(h.listEggs))
		r.Get("/{nest}/eggs/{egg}", w(h.viewEgg))
	})
}

// bind loads a row by its numeric route parameter, like Laravel's route
// model binding: a missing row (or non-numeric id) is a 404.
func bind[T any](r *http.Request, db *sqlx.DB, param, query string, extra ...any) (*T, error) {
	id, err := strconv.ParseUint(chi.URLParam(r, param), 10, 64)
	if err != nil {
		return nil, api.ErrNotFound
	}
	var out T
	args := append([]any{id}, extra...)
	if err := db.GetContext(r.Context(), &out, query, args...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, api.ErrNotFound
		}
		return nil, err
	}
	return &out, nil
}

func includes(r *http.Request) api.Includes { return api.ParseIncludes(r.URL.Query().Get("include")) }

func (h *Handler) validator() *api.Validator { return &api.Validator{DB: h.DB} }

// resourceURL builds the meta.resource link returned on creation.
func resourceURL(r *http.Request, path string) string {
	u := api.RequestURL(r)
	// Strip the collection path to get the API root.
	if i := indexOf(u, "/api/application"); i >= 0 {
		u = u[:i]
	}
	return u + "/api/application" + path
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// paginate runs a COUNT and a page query and renders a Fractal list.
func paginate[T any](w http.ResponseWriter, r *http.Request, db *sqlx.DB, table string, lq *api.ListQuery, render func(*T) (api.Item, error)) error {
	var total int
	if err := db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM `"+table+"`"+lq.WhereSQL(), lq.Args...); err != nil {
		return err
	}
	var rows []T
	if err := db.SelectContext(r.Context(), &rows, "SELECT * FROM `"+table+"`"+lq.WhereSQL()+lq.OrderSQL("")+lq.LimitSQL(), lq.Args...); err != nil {
		return err
	}
	list := api.List{}
	for i := range rows {
		it, err := render(&rows[i])
		if err != nil {
			return err
		}
		list.Data = append(list.Data, it)
	}
	list.Meta = api.Pagination(r, total, len(rows), lq.Page, lq.PerPage)
	api.WriteJSON(w, http.StatusOK, list)
	return nil
}

func created(w http.ResponseWriter, r *http.Request, it api.Item, path string) error {
	it.Meta = map[string]any{"resource": resourceURL(r, path)}
	api.WriteJSON(w, http.StatusCreated, it)
	return nil
}
