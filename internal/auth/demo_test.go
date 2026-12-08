package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sylphiras/phoenix-panel/internal/demo"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

func TestDemoAccountIsReadOnly(t *testing.T) {
	demo.Configure(true, "demo")
	t.Cleanup(func() { demo.Configure(false, "") })
	current := &models.User{ID: 1, Username: "demo"}
	a := &Authenticator{Sessions: func(*http.Request) (*models.User, error) { return current, nil }}
	h := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))

	for _, tc := range []struct {
		user   string
		method string
		want   int
	}{
		{"demo", http.MethodGet, http.StatusNoContent},
		{"demo", http.MethodPost, http.StatusForbidden},
		{"demo", http.MethodPut, http.StatusForbidden},
		{"demo", http.MethodDelete, http.StatusForbidden},
		{"alice", http.MethodPost, http.StatusNoContent},
	} {
		current.Username = tc.user
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, "/api/client/account/password", nil))
		if rec.Code != tc.want {
			t.Errorf("%s %s: got %d, want %d", tc.user, tc.method, rec.Code, tc.want)
		}
	}
}
