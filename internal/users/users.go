// Package users implements Pterodactyl's user services: creation, deletion
// and password reset tokens.
package users

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

// Languages lists the language codes accepted for users.language. Phoenix
// translates in the frontend; "en" is what Pterodactyl ships.
var Languages = []string{"en"}

// LanguagesCSV is Languages for an "in:" rule.
func LanguagesCSV() string { return strings.Join(Languages, ",") }

// usernameRe is Pterodactyl\Rules\Username::VALIDATION_REGEX.
var usernameRe = regexp.MustCompile(`^[a-z0-9]([\w\.-]+)[a-z0-9]$`)

// UsernameRule is Pterodactyl\Rules\Username (rule code p_username).
type UsernameRule struct{}

func (UsernameRule) Name() string   { return "p_username" }
func (UsernameRule) Implicit() bool { return false }
func (UsernameRule) Validate(_ context.Context, _ *api.Validator, _ string, value any) (string, error) {
	s, _ := value.(string)
	if usernameRe.MatchString(strings.ToLower(s)) {
		return "", nil
	}
	return "The :attribute must start and end with alpha-numeric characters and\n                contain only letters, numbers, dashes, underscores, and periods.", nil
}

// CreateInput is the data for a new user.
type CreateInput struct {
	ExternalID *string
	Email      string
	Username   string
	Password   string
	Language   *string
	RootAdmin  bool
	NameFirst  string
	NameLast   string
}

// AppKey is used to derive password reset tokens (Laravel hashes them with
// HMAC-SHA256 keyed by APP_KEY). Set at startup.
var AppKey string

// Create mirrors UserCreationService: hashes the password, or sets a random
// one and returns a password reset token for the "set up your account" mail.
func Create(ctx context.Context, db *sqlx.DB, in CreateInput) (*models.User, *string, error) {
	var resetToken *string
	password := in.Password
	if password == "" {
		password = hash.RandomString(30)
		tok := NewResetToken()
		resetToken = &tok
	}
	hashed, err := hash.Make(password)
	if err != nil {
		return nil, nil, err
	}
	lang := "en"
	if in.Language != nil && *in.Language != "" {
		lang = *in.Language
	}
	now := time.Now()
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	res, err := tx.ExecContext(ctx, `INSERT INTO users (external_id, uuid, username, email, name_first, name_last, password, language, root_admin, use_totp, gravatar, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 1, ?, ?)`,
		in.ExternalID, uuid.NewString(), in.Username, in.Email, in.NameFirst, in.NameLast, hashed, lang, in.RootAdmin, now, now)
	if err != nil {
		return nil, nil, err
	}
	id, _ := res.LastInsertId()
	if resetToken != nil {
		if err := storeResetToken(ctx, tx, in.Email, *resetToken); err != nil {
			return nil, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	var u models.User
	if err := db.GetContext(ctx, &u, "SELECT * FROM users WHERE id = ?", id); err != nil {
		return nil, nil, err
	}
	return &u, resetToken, nil
}

// NewResetToken mirrors DatabaseTokenRepository::createNewToken.
func NewResetToken() string {
	m := hmac.New(sha256.New, []byte(AppKey))
	m.Write([]byte(hash.RandomString(40)))
	return hex.EncodeToString(m.Sum(nil))
}

func storeResetToken(ctx context.Context, tx *sqlx.Tx, email, token string) error {
	hashed, err := hash.Make(token)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM password_resets WHERE email = ?", email); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO password_resets (email, token, created_at) VALUES (?, ?, ?)", email, hashed, time.Now())
	return err
}

// CreateResetToken stores and returns a new password reset token.
func CreateResetToken(ctx context.Context, db *sqlx.DB, email string) (string, error) {
	tok := NewResetToken()
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback() //nolint:errcheck
	if err := storeResetToken(ctx, tx, email, tok); err != nil {
		return "", err
	}
	return tok, tx.Commit()
}

// Delete mirrors UserDeletionService: refuses users who own servers.
func Delete(ctx context.Context, db *sqlx.DB, id uint32) error {
	var n int
	if err := db.GetContext(ctx, &n, "SELECT COUNT(*) FROM servers WHERE owner_id = ?", id); err != nil {
		return err
	}
	if n > 0 {
		return api.Display("DisplayException", "Cannot delete a user with active servers attached to their account. Please delete their servers before continuing.")
	}
	if Revoke != nil {
		Revoke(ctx, id)
	}
	_, err := db.ExecContext(ctx, "DELETE FROM users WHERE id = ?", id)
	return err
}

// Revoke is called when a user is deleted or changes their password, to
// disconnect them from websockets and SFTP on every node (RevocationListener).
// It is set by the server package at startup.
var Revoke func(ctx context.Context, userID uint32)

// InvalidateSessions runs the PasswordChanged listeners.
func InvalidateSessions(ctx context.Context, _ *sqlx.DB, userID uint32) error {
	if Revoke != nil {
		Revoke(ctx, userID)
	}
	return nil
}
