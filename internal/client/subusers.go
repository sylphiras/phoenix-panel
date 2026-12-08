package client

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
	"github.com/sylphiras/phoenix-panel/internal/users"
)

// allowedPermissions is Permission::permissions() flattened to "prefix.key".
var allowedPermissions = func() []string {
	var doc struct {
		Attributes struct {
			Permissions json.RawMessage `json:"permissions"`
		} `json:"attributes"`
	}
	_ = json.Unmarshal(permissionsJSON, &doc)
	decoded, _ := orderedmap.Decode(doc.Attributes.Permissions)
	groups, _ := decoded.(*orderedmap.Map)
	var out []string
	if groups == nil {
		return out
	}
	for _, prefix := range groups.Keys() {
		g, _ := groups.Get(prefix)
		gm, _ := g.(*orderedmap.Map)
		if gm == nil {
			continue
		}
		keys, _ := gm.Get("keys")
		km, _ := keys.(*orderedmap.Map)
		if km == nil {
			continue
		}
		for _, k := range km.Keys() {
			out = append(out, prefix+"."+k)
		}
	}
	return out
}()

// phpList is a PHP array of strings that may have gaps in its keys (after
// array_unique), so it encodes as a JSON object when it is not a list.
type phpList struct {
	keys   []int
	values []string
}

func (p phpList) MarshalJSON() ([]byte, error) {
	sequential := true
	for i, k := range p.keys {
		if k != i {
			sequential = false
		}
	}
	if sequential {
		if p.values == nil {
			return []byte("[]"), nil
		}
		return json.Marshal(p.values)
	}
	m := orderedmap.New()
	for i, k := range p.keys {
		m.Set(strconv.Itoa(k), p.values[i])
	}
	return json.Marshal(m)
}

// inputStrings returns the string values of a list input.
func inputStrings(v any) []string {
	var out []string
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			} else {
				out = append(out, api.Input{"v": e}.String("v"))
			}
		}
	case *orderedmap.Map:
		for _, k := range t.Keys() {
			e, _ := t.Get(k)
			out = append(out, api.Input{"v": e}.String("v"))
		}
	case map[string]any:
		for _, k := range api.SortedKeys(t) {
			out = append(out, api.Input{"v": t[k]}.String("v"))
		}
	}
	return out
}

// defaultPermissions is SubuserController::getDefaultPermissions.
func defaultPermissions(in api.Input) phpList {
	var merged []string
	for _, p := range inputStrings(in["permissions"]) {
		if slices.Contains(allowedPermissions, p) {
			merged = append(merged, p)
		}
	}
	merged = append(merged, PermWebsocketConnect)
	var out phpList
	for i, p := range merged {
		if !slices.Contains(out.values, p) {
			out.keys = append(out.keys, i)
			out.values = append(out.values, p)
		}
	}
	return out
}

// authorizeSubuserRequest is SubuserRequest::authorize.
func authorizeSubuserRequest(r *http.Request, permission string, in api.Input) error {
	if err := authorize(r, permission); err != nil {
		return err
	}
	sc, u := srv(r), user(r)
	if sc.TargetUser != nil && sc.TargetUser.UUID == u.UUID {
		return api.ErrUnauthorized
	}
	if r.Method == http.MethodPost && in != nil {
		if v, ok := in["permissions"]; ok {
			switch v.(type) {
			case nil, []any, map[string]any, *orderedmap.Map:
			default:
				// validatePermissionsCanBeAssigned(array $permissions) is
				// called with a scalar, which PHP rejects with a TypeError.
				return api.NewError(http.StatusInternalServerError, "TypeError", "An unexpected error was encountered while processing this request, please try again.")
			}
			if u.RootAdmin || u.ID == sc.Server.OwnerID {
				return nil
			}
			mine := userPermissions(sc, u)
			for _, p := range inputStrings(in["permissions"]) {
				if !slices.Contains(mine, p) {
					return api.NewError(http.StatusForbidden, "HttpForbiddenException", "Cannot assign permissions to a subuser that your account does not actively possess.")
				}
			}
		}
	}
	return nil
}

func (h *Handler) listSubusers(w http.ResponseWriter, r *http.Request) error {
	if err := authorizeSubuserRequest(r, PermUserRead, nil); err != nil {
		return err
	}
	list, err := h.subuserItems(r.Context(), srv(r).Server.ID)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, list)
	return nil
}

func (h *Handler) viewSubuser(w http.ResponseWriter, r *http.Request) error {
	if err := authorizeSubuserRequest(r, PermUserRead, nil); err != nil {
		return err
	}
	it, err := h.subuserItem(r.Context(), srv(r).Target)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

var usernameStrip = regexp.MustCompile(`[^\w.-]+`)

func (h *Handler) storeSubuser(w http.ResponseWriter, r *http.Request) error {
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := authorizeSubuserRequest(r, PermUserCreate, in); err != nil {
		return err
	}
	if err := h.validator().Validate(r.Context(), in, api.Rules{
		{Field: "email", Rules: "required|email:strict|between:1,191"},
		{Field: "permissions", Rules: "required|array"},
		{Field: "permissions.*", Rules: "string"},
	}); err != nil {
		return err
	}
	ctx := r.Context()
	sc := srv(r)
	email := in.String("email")
	perms := defaultPermissions(in)

	var target models.User
	var resetToken *string
	created := false
	err = h.DB.GetContext(ctx, &target, "SELECT * FROM users WHERE email = ? LIMIT 1", email)
	switch {
	case err == nil:
		if sc.Server.OwnerID == target.ID {
			return api.Display("UserIsServerOwnerException", "You cannot add the server owner as a subuser for this server.")
		}
		var n int
		if err := h.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM subusers WHERE user_id = ? AND server_id = ?", target.ID, sc.Server.ID); err != nil {
			return err
		}
		if n != 0 {
			return api.Display("ServerSubuserExistsException", "A user with that email address is already assigned as a subuser for this server.")
		}
	case errors.Is(err, sql.ErrNoRows):
		local := strings.TrimLeft(email, "@")
		if i := strings.IndexByte(local, '@'); i >= 0 {
			local = local[:i]
		}
		username := usernameStrip.ReplaceAllString(local, "")
		if len(username) > 64 {
			username = username[:64]
		}
		username += hash.RandomString(3)
		u, tok, err := users.Create(ctx, h.DB, users.CreateInput{Email: email, Username: username, NameFirst: "Server", NameLast: "Subuser"})
		if err != nil {
			return err
		}
		target, resetToken, created = *u, tok, true
	default:
		return err
	}
	permJSON, err := json.Marshal(perms)
	if err != nil {
		return err
	}
	now := time.Now()
	res, err := h.DB.ExecContext(ctx, "INSERT INTO subusers (user_id, server_id, permissions, created_at, updated_at) VALUES (?, ?, ?, ?, ?)", target.ID, sc.Server.ID, string(permJSON), now, now)
	if err != nil {
		return err
	}
	if created && h.Notify != nil {
		if err := h.Notify.AccountCreated(ctx, target.ID, resetToken); err != nil {
			h.Log.Warn("sending account created mail failed", "error", err)
		}
	}
	if h.Notify != nil {
		h.Notify.AddedToServer(&target, sc.Server.Name, sc.Server.UUIDShort)
	}
	h.log(r, serverEvent(r, "server:subuser.create").Subject(models.MorphUser, uint64(target.ID)).
		Property("email", email).Property("permissions", perms))
	id, _ := res.LastInsertId()
	sub := &models.Subuser{ID: uint32(id), UserID: target.ID, ServerID: sc.Server.ID, Permissions: models.JSON(permJSON)}
	it, err := h.subuserItem(ctx, sub)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func sortedPerms(raw []byte) []string {
	out := []string{}
	if decoded, err := orderedmap.Decode(raw); err == nil {
		out = append(out, inputStrings(decoded)...)
	}
	sort.Strings(out)
	return out
}

func (h *Handler) updateSubuser(w http.ResponseWriter, r *http.Request) error {
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := authorizeSubuserRequest(r, PermUserUpdate, in); err != nil {
		return err
	}
	if err := h.validator().Validate(r.Context(), in, api.Rules{
		{Field: "permissions", Rules: "required|array"},
		{Field: "permissions.*", Rules: "string"},
	}); err != nil {
		return err
	}
	ctx := r.Context()
	sc := srv(r)
	perms := defaultPermissions(in)
	newSorted := slices.Clone(perms.values)
	sort.Strings(newSorted)
	if newSorted == nil {
		newSorted = []string{}
	}
	current := sortedPerms(sc.Target.Permissions)
	if !slices.Equal(newSorted, current) {
		permJSON, err := json.Marshal(perms)
		if err != nil {
			return err
		}
		if _, err := h.DB.ExecContext(ctx, "UPDATE subusers SET permissions = ?, updated_at = NOW() WHERE id = ?", string(permJSON), sc.Target.ID); err != nil {
			return err
		}
		h.revokeServerAccess(sc, sc.TargetUser.UUID)
		h.log(r, serverEvent(r, "server:subuser.update").Subject(models.MorphUser, uint64(sc.TargetUser.ID)).
			Property("email", sc.TargetUser.Email).Property("old", current).Property("new", newSorted).Property("revoked", true))
	}
	var fresh models.Subuser
	if err := h.DB.GetContext(ctx, &fresh, "SELECT * FROM subusers WHERE id = ?", sc.Target.ID); err != nil {
		return err
	}
	it, err := h.subuserItem(ctx, &fresh)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) deleteSubuser(w http.ResponseWriter, r *http.Request) error {
	if err := authorizeSubuserRequest(r, PermUserDelete, nil); err != nil {
		return err
	}
	sc := srv(r)
	if _, err := h.DB.ExecContext(r.Context(), "DELETE FROM subusers WHERE id = ?", sc.Target.ID); err != nil {
		return err
	}
	if h.Notify != nil {
		h.Notify.RemovedFromServer(sc.TargetUser, sc.Server.Name)
	}
	h.revokeServerAccess(sc, sc.TargetUser.UUID)
	h.log(r, serverEvent(r, "server:subuser.delete").Subject(models.MorphUser, uint64(sc.TargetUser.ID)).
		Property("email", sc.TargetUser.Email).Property("revoked", true))
	api.NoContent(w)
	return nil
}

// revokeServerAccess is RevokeSftpAccessJob for one server: Wings drops the
// user's SFTP and websocket sessions. Failures are ignored, like the job's
// retries against an offline node.
func (h *Handler) revokeServerAccess(sc *serverCtx, userUUID string) {
	if h.Wings == nil {
		return
	}
	node, serverUUID := *sc.Node, sc.Server.UUID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := h.Wings.DeauthorizeUser(ctx, &node, userUUID, []string{serverUUID}); err != nil {
			h.Log.Warn("revoking subuser access failed", "server", serverUUID, "error", err)
		}
	}()
}
