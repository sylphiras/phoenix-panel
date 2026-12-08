package application

import (
	"context"

	"github.com/sylphiras/phoenix-panel/internal/api"
)

// uniqueDatabase is Rule::unique('databases') scoped to the server and the
// generated (prefixed) database name.
type uniqueDatabase struct {
	h        *Handler
	serverID uint32
	name     string
}

func (uniqueDatabase) Name() string   { return "unique" }
func (uniqueDatabase) Implicit() bool { return false }
func (u uniqueDatabase) Validate(ctx context.Context, _ *api.Validator, _ string, value any) (string, error) {
	// Like Pterodactyl, this compares both the raw and the prefixed name, so
	// duplicates are actually caught by the management service.
	raw, _ := value.(string)
	var n int
	if err := u.h.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM `databases` WHERE `database` = ? AND server_id = ? AND `database` = ?", raw, u.serverID, u.name); err != nil {
		return "", err
	}
	if n > 0 {
		return "The :attribute has already been taken.", nil
	}
	return "", nil
}
