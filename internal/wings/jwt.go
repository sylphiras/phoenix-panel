package wings

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
)

// JWTOptions configures NodeJWT.
type JWTOptions struct {
	Expires      time.Time
	User         *models.User
	IdentifiedBy string
	Subject      string
	Claims       [][2]any
	Scope        string
}

// NodeJWT is NodeJWTService::handle: an HS256 token signed with the node's
// daemon token.
func NodeJWT(e *laravel.Encrypter, appURL string, n *models.Node, o JWTOptions) (string, error) {
	key, err := e.DecryptString(n.DaemonToken)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(o.IdentifiedBy))
	jti := hex.EncodeToString(sum[:])
	header := orderedmap.New()
	header.Set("typ", "JWT")
	header.Set("alg", "HS256")
	header.Set("jti", jti)
	now := time.Now()
	claims := orderedmap.New()
	claims.Set("iss", appURL)
	claims.Set("aud", []string{BaseURL(n)})
	claims.Set("jti", jti)
	claims.Set("iat", now.Unix())
	claims.Set("nbf", now.Add(-5*time.Minute).Unix())
	if !o.Expires.IsZero() {
		claims.Set("exp", o.Expires.Unix())
	}
	if o.Subject != "" {
		claims.Set("sub", o.Subject)
		header.Set("sub", o.Subject)
	}
	for _, c := range o.Claims {
		claims.Set(c[0].(string), c[1])
	}
	claims.Set("scope", o.Scope)
	if o.User != nil {
		claims.Set("user_uuid", o.User.UUID)
	}
	claims.Set("unique_id", hash.RandomString(16))
	hb, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	cb, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString(hb) + "." + enc.EncodeToString(cb)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(signing))
	return signing + "." + enc.EncodeToString(mac.Sum(nil)), nil
}
