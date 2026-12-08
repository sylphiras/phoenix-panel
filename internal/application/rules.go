package application

import (
	"context"
	"encoding/json"
	"fmt"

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

// unassignedAllocation is Rule::exists('allocations', 'id') limited to
// allocations that no server uses yet.
type unassignedAllocation struct{ h *Handler }

func (unassignedAllocation) Name() string   { return "exists" }
func (unassignedAllocation) Implicit() bool { return false }
func (u unassignedAllocation) Validate(ctx context.Context, _ *api.Validator, _ string, value any) (string, error) {
	var n int
	if err := u.h.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM allocations WHERE id = ? AND server_id IS NULL", fmt.Sprint(value)); err != nil {
		return "", err
	}
	if n == 0 {
		return "The selected :attribute is invalid.", nil
	}
	return "", nil
}

// phpTruthy reports whether a decoded input value is truthy in PHP.
func phpTruthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != "" && t != "0"
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	case json.Number:
		f, _ := t.Float64()
		return f != 0
	}
	return true
}
