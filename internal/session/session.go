// Package session implements browser sessions the way Pterodactyl's "web"
// middleware group does: a session cookie, a CSRF token that the frontend
// echoes back in the X-XSRF-TOKEN header, a "remember me" cookie tied to
// users.remember_token, and rows in the `sessions` table.
package session

import (
	"context"
	"crypto/sha1"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

// Store keeps sessions in the `sessions` table.
type Store struct {
	DB  *sqlx.DB
	Enc *laravel.Encrypter
	// Cookie is the session cookie name (SESSION_COOKIE, default
	// "<slug of APP_NAME>_session").
	Cookie string
	// Lifetime is how long an idle session lives (SESSION_LIFETIME).
	Lifetime time.Duration
	// Secure marks cookies Secure (SESSION_SECURE_COOKIE, or an https APP_URL).
	Secure bool
	// SameSite is the cookies' SameSite mode (SESSION_SAME_SITE).
	SameSite http.SameSite
	Now      func() time.Time
}

// Session is one browser session.
type Session struct {
	ID     string
	UserID *uint32
	Data   map[string]json.RawMessage
	Token  string

	store     *Store
	oldID     string
	dirty     bool
	loggedOut bool
	remember  *http.Cookie
	user      *models.User
}

type ctxKey struct{}

// From returns the request's session. It panics without the middleware.
func From(r *http.Request) *Session {
	s, _ := r.Context().Value(ctxKey{}).(*Session)
	return s
}

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9]{40}$`)

func (st *Store) now() time.Time {
	if st.Now != nil {
		return st.Now()
	}
	return time.Now()
}

// RememberCookie is the name Laravel gives the "web" guard's remember cookie.
func RememberCookie() string {
	sum := sha1.Sum([]byte("Illuminate\\Auth\\SessionGuard"))
	return "remember_web_" + hex.EncodeToString(sum[:])
}

// Middleware starts the session, checks the CSRF token on state-changing
// requests (except the given path prefixes) and saves the session after the
// handler ran.
func (st *Store) Middleware(csrfExcept ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s, err := st.load(r)
			if err != nil {
				api.WriteError(w, r, nil, err)
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, s))
			if needsCSRF(r, csrfExcept) && !s.validCSRF(r) {
				api.WriteError(w, r, nil, api.NewError(419, "HttpException", "CSRF token mismatch."))
				return
			}
			sw := &saveWriter{ResponseWriter: w, save: func() { st.writeCookies(w, r, s) }}
			next.ServeHTTP(sw, r)
			sw.flushHeaders()
		})
	}
}

// saveWriter saves the session and sets cookies just before the response
// headers go out.
type saveWriter struct {
	http.ResponseWriter
	save  func()
	saved bool
}

func (w *saveWriter) flushHeaders() {
	if !w.saved {
		w.saved = true
		w.save()
	}
}

func (w *saveWriter) WriteHeader(code int) {
	w.flushHeaders()
	w.ResponseWriter.WriteHeader(code)
}

func (w *saveWriter) Write(b []byte) (int, error) {
	w.flushHeaders()
	return w.ResponseWriter.Write(b)
}

func (w *saveWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func needsCSRF(r *http.Request, except []string) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	for _, p := range except {
		if strings.HasPrefix(r.URL.Path, p) {
			return false
		}
	}
	return true
}

func (s *Session) validCSRF(r *http.Request) bool {
	tok := r.Header.Get("X-CSRF-TOKEN")
	if tok == "" {
		tok = r.Header.Get("X-XSRF-TOKEN")
	}
	if tok == "" {
		if err := r.ParseForm(); err == nil {
			tok = r.PostForm.Get("_token")
		}
	}
	return tok != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(s.Token)) == 1
}

type payload struct {
	Token string                     `json:"_token"`
	Data  map[string]json.RawMessage `json:"data"`
}

func (st *Store) load(r *http.Request) (*Session, error) {
	s := &Session{store: st, Data: map[string]json.RawMessage{}}
	if c, err := r.Cookie(st.Cookie); err == nil && idPattern.MatchString(c.Value) {
		var row struct {
			UserID       *uint32 `db:"user_id"`
			Payload      string  `db:"payload"`
			LastActivity int64   `db:"last_activity"`
		}
		err := st.DB.GetContext(r.Context(), &row, "SELECT user_id, payload, last_activity FROM sessions WHERE id = ?", c.Value)
		switch {
		case err == nil && time.Unix(row.LastActivity, 0).Add(st.Lifetime).After(st.now()):
			raw, _ := base64.StdEncoding.DecodeString(row.Payload)
			var p payload
			if json.Unmarshal(raw, &p) == nil && p.Token != "" {
				s.ID, s.UserID, s.Token = c.Value, row.UserID, p.Token
				if p.Data != nil {
					s.Data = p.Data
				}
			}
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return nil, err
		}
	}
	if s.ID == "" {
		s.ID = hash.RandomString(40)
		s.Token = hash.RandomString(40)
		s.dirty = true
	}
	// A valid remember-me cookie logs the user back in.
	if s.UserID == nil {
		if u := st.viaRemember(r); u != nil {
			s.UserID = &u.ID
			s.user = u
			s.dirty = true
		}
	}
	return s, nil
}

func (st *Store) viaRemember(r *http.Request) *models.User {
	c, err := r.Cookie(RememberCookie())
	if err != nil || st.Enc == nil {
		return nil
	}
	v, err := st.Enc.DecryptString(c.Value)
	if err != nil {
		return nil
	}
	parts := strings.SplitN(v, "|", 3)
	if len(parts) != 3 {
		return nil
	}
	id, err := strconv.ParseUint(parts[0], 10, 32)
	if err != nil {
		return nil
	}
	var u models.User
	if err := st.DB.GetContext(r.Context(), &u, "SELECT * FROM users WHERE id = ?", id); err != nil {
		return nil
	}
	if u.RememberToken == nil || *u.RememberToken == "" || subtle.ConstantTimeCompare([]byte(*u.RememberToken), []byte(parts[1])) != 1 {
		return nil
	}
	if subtle.ConstantTimeCompare([]byte(u.Password), []byte(parts[2])) != 1 {
		return nil
	}
	return &u
}

func (st *Store) writeCookies(w http.ResponseWriter, r *http.Request, s *Session) {
	ctx := context.WithoutCancel(r.Context())
	now := st.now()
	if s.oldID != "" {
		_, _ = st.DB.ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", s.oldID)
	}
	raw, _ := json.Marshal(payload{Token: s.Token, Data: s.Data})
	ip := auth.ClientIP(r)
	ua := r.UserAgent()
	if len(ua) > 500 {
		ua = ua[:500]
	}
	_, err := st.DB.ExecContext(ctx, `INSERT INTO sessions (id, user_id, ip_address, user_agent, payload, last_activity) VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE user_id = VALUES(user_id), ip_address = VALUES(ip_address), user_agent = VALUES(user_agent), payload = VALUES(payload), last_activity = VALUES(last_activity)`,
		s.ID, s.UserID, ip, ua, base64.StdEncoding.EncodeToString(raw), now.Unix())
	if err != nil {
		return
	}
	expires := now.Add(st.Lifetime)
	http.SetCookie(w, &http.Cookie{Name: st.Cookie, Value: s.ID, Path: "/", Expires: expires, MaxAge: int(st.Lifetime.Seconds()),
		HttpOnly: true, Secure: st.Secure, SameSite: st.SameSite})
	// Readable by the frontend, which sends it back as X-XSRF-TOKEN.
	http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: s.Token, Path: "/", Expires: expires, MaxAge: int(st.Lifetime.Seconds()),
		Secure: st.Secure, SameSite: st.SameSite})
	if s.remember != nil {
		http.SetCookie(w, s.remember)
	}
}

// User returns the logged-in user, or nil.
func (s *Session) User(ctx context.Context) (*models.User, error) {
	if s == nil || s.UserID == nil {
		return nil, nil
	}
	if s.user != nil {
		return s.user, nil
	}
	var u models.User
	err := s.store.DB.GetContext(ctx, &u, "SELECT * FROM users WHERE id = ?", *s.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		s.UserID = nil
		s.dirty = true
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.user = &u
	return &u, nil
}

// Resolver adapts the store for auth.Authenticator.Sessions.
func Resolver(r *http.Request) (*models.User, error) {
	s := From(r)
	if s == nil {
		return nil, nil
	}
	return s.User(r.Context())
}

// Get decodes a value stored under key into v. It reports whether the key
// was set.
func (s *Session) Get(key string, v any) bool {
	raw, ok := s.Data[key]
	if !ok {
		return false
	}
	return json.Unmarshal(raw, v) == nil
}

// Put stores a value.
func (s *Session) Put(key string, v any) {
	raw, _ := json.Marshal(v)
	s.Data[key] = raw
	s.dirty = true
}

// Forget removes a value.
func (s *Session) Forget(key string) {
	delete(s.Data, key)
	s.dirty = true
}

// Regenerate gives the session a new id, keeping its data.
func (s *Session) Regenerate() {
	if s.oldID == "" {
		s.oldID = s.ID
	}
	s.ID = hash.RandomString(40)
	s.dirty = true
}

// Login stores the user in a fresh session. With remember set, a
// remember-me cookie is issued too (and users.remember_token created if
// missing), like Auth::login($user, true).
func (s *Session) Login(ctx context.Context, u *models.User, remember bool) error {
	s.Regenerate()
	s.UserID = &u.ID
	s.user = u
	if !remember || s.store.Enc == nil {
		return nil
	}
	if u.RememberToken == nil || *u.RememberToken == "" {
		tok := hash.RandomString(60)
		if _, err := s.store.DB.ExecContext(ctx, "UPDATE users SET remember_token = ? WHERE id = ?", tok, u.ID); err != nil {
			return err
		}
		u.RememberToken = &tok
	}
	v, err := s.store.Enc.EncryptString(fmt.Sprintf("%d|%s|%s", u.ID, *u.RememberToken, u.Password))
	if err != nil {
		return err
	}
	// Laravel's remember cookie lasts 400 days.
	life := 400 * 24 * time.Hour
	s.remember = &http.Cookie{Name: RememberCookie(), Value: v, Path: "/", Expires: s.store.now().Add(life), MaxAge: int(life.Seconds()),
		HttpOnly: true, Secure: s.store.Secure, SameSite: s.store.SameSite}
	return nil
}

// Logout mirrors Auth::logout() + session invalidate + token regenerate:
// it cycles the remember token, empties the session and gives it a new id
// and CSRF token.
func (s *Session) Logout(ctx context.Context) error {
	if s.UserID != nil {
		if _, err := s.store.DB.ExecContext(ctx, "UPDATE users SET remember_token = ? WHERE id = ?", hash.RandomString(60), *s.UserID); err != nil {
			return err
		}
	}
	s.UserID, s.user = nil, nil
	s.Data = map[string]json.RawMessage{}
	s.Regenerate()
	s.Token = hash.RandomString(40)
	s.remember = &http.Cookie{Name: RememberCookie(), Value: "", Path: "/", MaxAge: -1, Expires: time.Unix(0, 0)}
	return nil
}

// Expired removes sessions idle for longer than the lifetime. Laravel does
// this as a lottery on requests; Phoenix calls it periodically.
func (st *Store) Expired(ctx context.Context) error {
	_, err := st.DB.ExecContext(ctx, "DELETE FROM sessions WHERE last_activity <= ?", st.now().Add(-st.Lifetime).Unix())
	return err
}

// DestroyForUser removes every session of a user except keep, used when a
// password changes (AuthenticateSession behaviour).
func (st *Store) DestroyForUser(ctx context.Context, userID uint32, keep string) error {
	_, err := st.DB.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND id <> ?", userID, keep)
	return err
}
