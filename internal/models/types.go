// Package models maps the Pterodactyl Panel database tables to Go structs.
//
// Table and column names match pterodactyl/panel exactly, so Phoenix reads
// and writes an existing Pterodactyl database without any conversion.
// Nullable columns are pointers. Columns Pterodactyl stores encrypted with
// APP_KEY are documented on the field and hold the raw payload; use
// internal/crypto/laravel to read them.
package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
)

// JSON is a JSON document stored in a longtext column (MariaDB's JSON type).
type JSON json.RawMessage

// Scan implements sql.Scanner.
func (j *JSON) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*j = nil
	case []byte:
		*j = append((*j)[:0], v...)
	case string:
		*j = JSON(v)
	default:
		return fmt.Errorf("models.JSON: cannot scan %T", src)
	}
	return nil
}

// Value implements driver.Valuer.
func (j JSON) Value() (driver.Value, error) {
	if j == nil {
		return nil, nil
	}
	if !json.Valid(j) {
		return nil, errors.New("models.JSON: invalid JSON")
	}
	return []byte(j), nil
}

// MarshalJSON implements json.Marshaler.
func (j JSON) MarshalJSON() ([]byte, error) {
	if j == nil {
		return []byte("null"), nil
	}
	return j, nil
}

// UnmarshalJSON implements json.Unmarshaler.
func (j *JSON) UnmarshalJSON(b []byte) error {
	*j = append((*j)[:0], b...)
	return nil
}

// Decode unmarshals the document into v.
func (j JSON) Decode(v any) error {
	if j == nil {
		return nil
	}
	return json.Unmarshal(j, v)
}

// Morph types used by Pterodactyl in polymorphic columns such as
// activity_logs.actor_type and activity_log_subjects.subject_type.
const (
	MorphUser       = `Pterodactyl\Models\User`
	MorphServer     = `Pterodactyl\Models\Server`
	MorphBackup     = `Pterodactyl\Models\Backup`
	MorphDatabase   = `Pterodactyl\Models\Database`
	MorphSchedule   = `Pterodactyl\Models\Schedule`
	MorphTask       = `Pterodactyl\Models\Task`
	MorphAllocation = `Pterodactyl\Models\Allocation`
	MorphSubuser    = `Pterodactyl\Models\Subuser`
	MorphApiKey     = `Pterodactyl\Models\ApiKey`
	MorphUserSSHKey = `Pterodactyl\Models\UserSSHKey`
)
