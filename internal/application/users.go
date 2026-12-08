package application

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/sylphiras/phoenix-panel/internal/activity"
	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/users"
)

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) error {
	if err := auth.Authorize(r, auth.ResourceUsers, auth.Read); err != nil {
		return err
	}
	lq, err := api.ParseListQuery(r, api.ListOptions{
		Filters:        []api.Filter{{Name: "email"}, {Name: "uuid"}, {Name: "username"}, {Name: "external_id"}},
		Sorts:          []api.Sort{{Name: "id"}, {Name: "uuid"}},
		DefaultPerPage: 50, Table: "users",
	})
	if err != nil {
		return err
	}
	t, inc := h.tc(r), includes(r)
	return paginate(w, r, h.DB, "users", lq, func(u *models.User) (api.Item, error) { return t.user(u, inc) })
}

func (h *Handler) viewUser(w http.ResponseWriter, r *http.Request) error {
	u, err := bind[models.User](r, h.DB, "user", "SELECT * FROM users WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceUsers, auth.Read); err != nil {
		return err
	}
	it, err := h.tc(r).user(u, includes(r))
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) viewExternalUser(w http.ResponseWriter, r *http.Request) error {
	if err := auth.Authorize(r, auth.ResourceUsers, auth.Read); err != nil {
		return err
	}
	var u models.User
	err := h.DB.GetContext(r.Context(), &u, "SELECT * FROM users WHERE external_id = ? LIMIT 1", chi.URLParam(r, "external_id"))
	if errors.Is(err, sql.ErrNoRows) {
		return api.ErrNotFound
	}
	if err != nil {
		return err
	}
	it, err := h.tc(r).user(&u, includes(r))
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

// userRules mirrors StoreUserRequest::rules (User::$validationRules plus the
// language and username rules from User::getRules).
func userRules(ignoreID *uint32) api.Rules {
	unique := func(col string) string {
		if ignoreID != nil {
			return fmt.Sprintf("unique:users,%s,%d,id", col, *ignoreID)
		}
		return "unique:users," + col
	}
	return api.Rules{
		{Field: "external_id", Rules: "sometimes|nullable|string|max:191|" + unique("external_id")},
		{Field: "email", Rules: "required|email|between:1,191|" + unique("email")},
		{Field: "username", Rules: "required|between:1,191|" + unique("username"), Extra: []api.Rule{users.UsernameRule{}}},
		{Field: "password", Rules: "sometimes|nullable|string"},
		{Field: "language", Rules: "string|in:" + users.LanguagesCSV()},
		{Field: "root_admin", Rules: "boolean"},
		{Field: "first_name", Rules: "required|string|between:1,191"},
		{Field: "last_name", Rules: "required|string|between:1,191"},
	}
}

var userAttributes = map[string]string{
	"external_id": "Third Party Identifier",
	"name_first":  "First Name",
	"name_last":   "Last Name",
	"root_admin":  "Root Administrator Status",
}

func (h *Handler) storeUser(w http.ResponseWriter, r *http.Request) error {
	if err := auth.Authorize(r, auth.ResourceUsers, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	rules := userRules(nil)
	v := h.validator()
	v.Attributes = userAttributes
	if err := v.Validate(r.Context(), in, rules); err != nil {
		return err
	}
	data := api.Validated(in, rules)

	u, resetToken, err := users.Create(r.Context(), h.DB, users.CreateInput{
		ExternalID: data.StringPtr("external_id"),
		Email:      data.String("email"),
		Username:   data.String("username"),
		Password:   data.String("password"),
		Language:   data.StringPtr("language"),
		RootAdmin:  data.Bool("root_admin"),
		NameFirst:  data.String("first_name"),
		NameLast:   data.String("last_name"),
	})
	if err != nil {
		return err
	}
	if h.Notify != nil {
		if err := h.Notify.AccountCreated(r.Context(), u.ID, resetToken); err != nil {
			h.Log.Warn("sending account created e-mail failed", "user", u.ID, "error", err)
		}
	}
	_ = h.Activity.Log(r.Context(), activity.FromRequest(r, "user:user.create").
		Subject(models.MorphUser, uint64(u.ID)).
		Property("email", u.Email).Property("username", u.Username).Property("admin", u.RootAdmin))

	it, err := h.tc(r).user(u, includes(r))
	if err != nil {
		return err
	}
	return created(w, r, it, fmt.Sprintf("/users/%d", u.ID))
}

func (h *Handler) updateUser(w http.ResponseWriter, r *http.Request) error {
	u, err := bind[models.User](r, h.DB, "user", "SELECT * FROM users WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceUsers, auth.Write); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	rules := userRules(&u.ID)
	v := h.validator()
	v.Attributes = userAttributes
	if err := v.Validate(r.Context(), in, rules); err != nil {
		return err
	}
	data := api.Validated(in, rules)

	sets := []string{}
	args := []any{}
	set := func(col string, val any) { sets = append(sets, "`"+col+"` = ?"); args = append(args, val) }
	if data.Has("external_id") {
		set("external_id", data.StringPtr("external_id"))
	}
	set("email", data.String("email"))
	set("username", data.String("username"))
	if data.Has("language") {
		set("language", data.String("language"))
	}
	if data.Has("root_admin") {
		set("root_admin", data.Bool("root_admin"))
	}
	set("name_first", data.String("first_name"))
	set("name_last", data.String("last_name"))
	passwordChanged := false
	if pw := data.String("password"); pw != "" {
		hashed, err := hash.Make(pw)
		if err != nil {
			return err
		}
		set("password", hashed)
		passwordChanged = true
	}
	set("updated_at", time.Now())
	args = append(args, u.ID)
	if _, err := h.DB.ExecContext(r.Context(), "UPDATE users SET "+join(sets)+" WHERE id = ?", args...); err != nil {
		return err
	}
	if passwordChanged {
		// PasswordChanged event: sign the user out of other sessions.
		if err := users.InvalidateSessions(r.Context(), h.DB, u.ID); err != nil {
			return err
		}
	}
	var fresh models.User
	if err := h.DB.GetContext(r.Context(), &fresh, "SELECT * FROM users WHERE id = ?", u.ID); err != nil {
		return err
	}
	it, err := h.tc(r).user(&fresh, includes(r))
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) deleteUser(w http.ResponseWriter, r *http.Request) error {
	u, err := bind[models.User](r, h.DB, "user", "SELECT * FROM users WHERE id = ?")
	if err != nil {
		return err
	}
	if err := auth.Authorize(r, auth.ResourceUsers, auth.Write); err != nil {
		return err
	}
	if err := users.Delete(r.Context(), h.DB, u.ID); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

func join(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += ", "
		}
		out += p
	}
	return out
}

var _ = uuid.New
