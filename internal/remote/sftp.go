package remote

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/activity"
	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/demo"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
	"github.com/sylphiras/phoenix-panel/internal/servers"
	"github.com/sylphiras/phoenix-panel/internal/sshkeys"
)

var errSFTPCredentials = api.NewError(http.StatusForbidden, "HttpForbiddenException", "Authorization credentials were not correct, please try again.")

func reverse(s string) string {
	b := []byte(s)
	slices.Reverse(b)
	return string(b)
}

// parseUsername splits "username.server" on the last period.
func parseUsername(v string) (username, server string) {
	parts := strings.SplitN(reverse(v), ".", 2)
	server = reverse(parts[0])
	if len(parts) > 1 {
		username = reverse(parts[1])
	}
	return username, server
}

func sftpThrottleKey(r *http.Request, username string) string {
	parts := strings.Split(reverse(username), ".")
	return strings.ToLower(reverse(parts[0]) + "|" + auth.ClientIP(r))
}

// sftpAuth is SftpAuthenticationController.
func (h *Handler) sftpAuth(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := h.validator().Validate(ctx, in, api.Rules{
		{Field: "type", Rules: "nullable|in:password,public_key"},
		{Field: "username", Rules: "required|string"},
		{Field: "password", Rules: "required|string"},
	}); err != nil {
		return err
	}
	rawUsername := in.String("username")
	username, serverID := parseUsername(rawUsername)
	if serverID == "" {
		return api.BadRequest("No valid server identifier was included in the request.")
	}
	key := sftpThrottleKey(r, rawUsername)
	if locked, secs := h.sftpAttempts.TooMany(key); locked {
		e := api.NewError(http.StatusTooManyRequests, "TooManyRequestsHttpException", fmt.Sprintf("Too many login attempts for this account, please try again in %d seconds.", secs))
		e.Headers = map[string]string{"Retry-After": strconv.Itoa(secs)}
		return e
	}
	reject := func(increment bool) error {
		if increment {
			h.sftpAttempts.Hit(key)
		}
		return errSFTPCredentials
	}

	var u models.User
	if err := h.DB.GetContext(ctx, &u, "SELECT * FROM users WHERE username = ? LIMIT 1", username); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return reject(true)
		}
		return err
	}
	// The public demo account's password is shown to everyone, so it must
	// never open SFTP.
	if demo.IsUser(&u) {
		return reject(false)
	}
	var s models.Server
	if err := h.DB.GetContext(ctx, &s, "SELECT * FROM servers WHERE (uuid = ? OR uuidShort = ?) AND node_id = ? LIMIT 1", serverID, serverID, node(r).ID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return reject(true)
		}
		return err
	}

	password := in.String("password")
	if in["type"] != "public_key" {
		if !hash.Check(password, u.Password) {
			e := activity.FromRequest(r, "auth:sftp.fail").Property("method", "password").Subject(models.MorphUser, uint64(u.ID))
			if err := h.Activity.Log(ctx, e); err != nil {
				return err
			}
			return reject(true)
		}
	} else {
		loaded := false
		matched := false
		if sshkeys.Supported(password) {
			k, err := sshkeys.Parse(password)
			switch {
			case err == nil:
				loaded = true
				var n int
				if err := h.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM user_ssh_keys WHERE user_id = ? AND fingerprint = ? AND deleted_at IS NULL", u.ID, k.Fingerprint); err != nil {
					return err
				}
				matched = n > 0
			case errors.Is(err, sshkeys.ErrDSA), errors.Is(err, sshkeys.ErrRSATooShort):
				// phpseclib loads these; they can never match a stored key.
				loaded = true
			}
		}
		if !matched {
			return reject(!loaded)
		}
	}

	var subuser *models.Subuser
	if !u.RootAdmin && s.OwnerID != u.ID {
		var su models.Subuser
		err := h.DB.GetContext(ctx, &su, "SELECT * FROM subusers WHERE server_id = ? AND user_id = ? LIMIT 1", s.ID, u.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			subuser = &su
		}
		perms := permissionList(subuser)
		if !slices.Contains(perms, "file.sftp") {
			e := activity.FromRequest(r, "server:sftp.denied").Actor(u.ID).Subject(models.MorphServer, uint64(s.ID))
			if err := h.Activity.Log(ctx, e); err != nil {
				return err
			}
			return api.NewError(http.StatusForbidden, "HttpForbiddenException", "You do not have permission to access SFTP for this server.")
		}
	}
	if err := h.validateCurrentState(ctx, &s); err != nil {
		return err
	}

	var perms any
	switch {
	case u.RootAdmin:
		perms = []string{"*", "admin.websocket.errors", "admin.websocket.install", "admin.websocket.transfer"}
	case u.ID == s.OwnerID:
		perms = []string{"*"}
	default:
		perms = []any{}
		if subuser != nil {
			if v := decodeJSON(subuser.Permissions); v != nil {
				perms = v
			}
		}
	}
	out := orderedmap.New()
	out.Set("user", u.UUID)
	out.Set("server", s.UUID)
	out.Set("permissions", perms)
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func permissionList(su *models.Subuser) []string {
	if su == nil {
		return nil
	}
	var perms []string
	_ = json.Unmarshal(su.Permissions, &perms)
	return perms
}

// validateCurrentState is Server::validateCurrentState.
func (h *Handler) validateCurrentState(ctx context.Context, s *models.Server) error {
	var maintenance bool
	if err := h.DB.GetContext(ctx, &maintenance, "SELECT maintenance_mode FROM nodes WHERE id = ?", s.NodeID); err != nil {
		return err
	}
	tr, err := h.transfer(ctx, s.ID)
	if err != nil {
		return err
	}
	msg := ""
	switch {
	case servers.IsSuspended(s):
		msg = "This server is currently suspended and the functionality requested is unavailable."
	case maintenance:
		msg = "The node of this server is currently under maintenance and the functionality requested is unavailable."
	case !servers.IsInstalled(s):
		msg = "This server has not yet completed its installation process, please try again later."
	case s.Status != nil && *s.Status == models.ServerStatusRestoringBackup:
		msg = "This server is currently restoring from a backup, please try again later."
	case tr != nil:
		msg = "This server is currently being transferred to a new machine, please try again later."
	default:
		return nil
	}
	return api.NewError(http.StatusConflict, "ServerStateConflictException", msg)
}

// --- Activity ---

var fractionalZ = regexp.MustCompile(`(\.\d+)Z$`)

// parseRFC3339 is Carbon::createFromFormat(DATE_RFC3339, ...).
func parseRFC3339(s string) (time.Time, bool) {
	s = fractionalZ.ReplaceAllString(s, "Z")
	for _, layout := range []string{"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// processActivity is ActivityProcessingController.
func (h *Handler) processActivity(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := h.validator().Validate(ctx, in, api.Rules{
		{Field: "data", Rules: "required|array"},
		{Field: "data.*", Rules: "array"},
		{Field: "data.*.user", Rules: "sometimes|nullable|uuid"},
		{Field: "data.*.server", Rules: "required|uuid"},
		{Field: "data.*.event", Rules: "required|string"},
		{Field: "data.*.metadata", Rules: "present|nullable|array"},
		{Field: "data.*.ip", Rules: "sometimes|nullable|ip"},
		{Field: "data.*.timestamp", Rules: "required|string"},
	}); err != nil {
		return err
	}
	// Read the entries again with their key order kept, for the metadata.
	var data []any
	if raw, err := orderedmap.Decode(bodyBytes(r)); err == nil {
		if m, ok := raw.(*orderedmap.Map); ok {
			if d, ok := m.Get("data"); ok {
				data, _ = toList(cleanInput("data", d))
			}
		}
	}

	type logRow struct {
		ip, event, props string
		when             time.Time
		actor            *uint32
	}
	var order []string
	logs := map[string][]logRow{}
	serverIDs := map[string]uint32{}
	for _, d := range data {
		datum, _ := d.(*orderedmap.Map)
		if datum == nil {
			continue
		}
		field := func(k string) any { v, _ := datum.Get(k); return v }
		serverUUID, _ := field("server").(string)
		event, _ := field("event").(string)
		if _, ok := serverIDs[serverUUID]; !ok {
			var id uint32
			err := h.DB.GetContext(ctx, &id, "SELECT id FROM servers WHERE node_id = ? AND uuid = ?", node(r).ID, serverUUID)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			serverIDs[serverUUID] = id
		}
		if !strings.HasPrefix(event, "server:") {
			continue
		}

		metadata := field("metadata")
		ts, _ := field("timestamp").(string)
		when, ok := parseRFC3339(ts)
		if !ok {
			h.Log.Warn("could not parse a Wings activity timestamp", "timestamp", ts)
			when = time.Now()
			merged := orderedmap.New()
			switch t := metadata.(type) {
			case *orderedmap.Map:
				for _, k := range t.Keys() {
					v, _ := t.Get(k)
					merged.Set(k, v)
				}
			case []any:
				for j, v := range t {
					merged.Set(strconv.Itoa(j), v)
				}
			}
			merged.Set("original_timestamp", ts)
			metadata = merged
		}
		if metadata == nil {
			metadata = []any{}
		}
		props, err := phpJSONEncode(metadata)
		if err != nil {
			return err
		}
		ip, _ := field("ip").(string)
		if ip == "" || ip == "0" {
			ip = "127.0.0.1"
		}
		if _, present := datum.Get("user"); !present {
			// Undefined array key: an ErrorException upstream.
			return api.NewError(http.StatusInternalServerError, "ErrorException", "An unexpected error was encountered while processing this request, please try again.")
		}
		row := logRow{ip: ip, event: event, props: props, when: when.UTC()}
		if userUUID, ok := field("user").(string); ok {
			var uid uint32
			err := h.DB.GetContext(ctx, &uid, "SELECT id FROM users WHERE uuid = ?", userUUID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil {
				row.actor = &uid
			}
		}
		if _, seen := logs[serverUUID]; !seen {
			order = append(order, serverUUID)
		}
		logs[serverUUID] = append(logs[serverUUID], row)
	}

	for _, key := range order {
		for _, row := range logs[key] {
			var actorType *string
			if row.actor != nil {
				t := models.MorphUser
				actorType = &t
			}
			res, err := h.DB.ExecContext(ctx, "INSERT INTO activity_logs (ip, event, properties, timestamp, actor_id, actor_type) VALUES (?, ?, ?, ?, ?, ?)",
				row.ip, row.event, row.props, row.when.Format("2006-01-02 15:04:05"), row.actor, actorType)
			if err != nil {
				return err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if _, err := h.DB.ExecContext(ctx, "INSERT INTO activity_log_subjects (activity_log_id, subject_id, subject_type) VALUES (?, ?, ?)", id, serverIDs[key], models.MorphServer); err != nil {
				return err
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	return nil
}

func toList(v any) ([]any, bool) {
	switch t := v.(type) {
	case []any:
		return t, true
	case map[string]any:
		keys := api.SortedKeys(t)
		out := make([]any, 0, len(keys))
		for _, k := range keys {
			out = append(out, t[k])
		}
		return out, true
	case *orderedmap.Map:
		out := make([]any, 0, t.Len())
		for _, k := range t.Keys() {
			v, _ := t.Get(k)
			out = append(out, v)
		}
		return out, true
	}
	return nil, false
}

// cleanInput applies Laravel's TrimStrings and ConvertEmptyStringsToNull to
// a decoded body value, keeping key order.
func cleanInput(key string, v any) any {
	switch t := v.(type) {
	case string:
		if key != "password" && key != "current_password" && key != "password_confirmation" {
			t = strings.TrimSpace(t)
		}
		if t == "" {
			return nil
		}
		return t
	case *orderedmap.Map:
		for _, k := range t.Keys() {
			vv, _ := t.Get(k)
			t.Set(k, cleanInput(k, vv))
		}
		return t
	case []any:
		for i, vv := range t {
			t[i] = cleanInput("", vv)
		}
		return t
	}
	return v
}

func bodyBytes(r *http.Request) []byte {
	if r.Body == nil {
		return nil
	}
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b))
	return b
}
