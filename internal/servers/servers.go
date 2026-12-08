// Package servers holds server logic shared by the Application API, the
// Client API and the Wings remote API.
package servers

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
)

// IsInstalled mirrors Server::isInstalled.
func IsInstalled(s *models.Server) bool {
	return s.Status == nil || (*s.Status != models.ServerStatusInstalling && *s.Status != models.ServerStatusInstallFailed)
}

// IsSuspended mirrors Server::isSuspended.
func IsSuspended(s *models.Server) bool {
	return s.Status != nil && *s.Status == models.ServerStatusSuspended
}

// Variable is an egg variable with this server's value (Server::variables()).
type Variable struct {
	models.EggVariable
	ServerValue *string `db:"server_value"`
}

// Variables returns the egg variables of the server's egg joined with the
// server's values.
func Variables(ctx context.Context, db *sqlx.DB, s *models.Server) ([]Variable, error) {
	var vars []Variable
	err := db.SelectContext(ctx, &vars, `SELECT egg_variables.*, server_variables.variable_value AS server_value
		FROM egg_variables
		LEFT JOIN server_variables ON server_variables.variable_id = egg_variables.id AND server_variables.server_id = ?
		WHERE egg_variables.egg_id = ?`, s.ID, s.EggID)
	return vars, err
}

// Environment mirrors EnvironmentService::handle: egg variables (server
// value or default), then STARTUP, P_SERVER_LOCATION, P_SERVER_UUID and
// P_SERVER_ALLOCATION_LIMIT.
func Environment(ctx context.Context, db *sqlx.DB, s *models.Server) (*orderedmap.Map, error) {
	vars, err := Variables(ctx, db, s)
	if err != nil {
		return nil, err
	}
	env := orderedmap.New()
	for _, v := range vars {
		if v.ServerValue != nil {
			env.Set(v.EnvVariable, *v.ServerValue)
		} else {
			env.Set(v.EnvVariable, v.DefaultValue)
		}
	}
	env.Set("STARTUP", s.Startup)
	var location *string
	var short string
	err = db.GetContext(ctx, &short, "SELECT locations.short FROM locations INNER JOIN nodes ON nodes.location_id = locations.id WHERE nodes.id = ?", s.NodeID)
	if err == nil {
		location = &short
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	env.Set("P_SERVER_LOCATION", location)
	env.Set("P_SERVER_UUID", s.UUID)
	env.Set("P_SERVER_ALLOCATION_LIMIT", s.AllocationLimit)
	return env, nil
}

// ResolvedEgg holds egg configuration after applying inheritance.
type ResolvedEgg struct {
	ConfigFiles     *string
	ConfigStartup   *string
	ConfigLogs      *string
	ConfigStop      *string
	Features        models.JSON
	FileDenylist    models.JSON
	ScriptInstall   *string
	ScriptEntry     string
	ScriptContainer string
}

// ResolveEgg mirrors the inherit_* and copy_script_* accessors of Egg.
func ResolveEgg(ctx context.Context, db *sqlx.DB, e *models.Egg) (*ResolvedEgg, error) {
	r := &ResolvedEgg{
		ConfigFiles: e.ConfigFiles, ConfigStartup: e.ConfigStartup, ConfigLogs: e.ConfigLogs, ConfigStop: e.ConfigStop,
		Features: e.Features, FileDenylist: e.FileDenylist,
		ScriptInstall: e.ScriptInstall, ScriptEntry: e.ScriptEntry, ScriptContainer: e.ScriptContainer,
	}
	if e.ConfigFrom != nil {
		var parent models.Egg
		if err := db.GetContext(ctx, &parent, "SELECT * FROM eggs WHERE id = ?", *e.ConfigFrom); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		} else if err == nil {
			if r.ConfigFiles == nil {
				r.ConfigFiles = parent.ConfigFiles
			}
			if r.ConfigStartup == nil {
				r.ConfigStartup = parent.ConfigStartup
			}
			if r.ConfigLogs == nil {
				r.ConfigLogs = parent.ConfigLogs
			}
			if r.ConfigStop == nil {
				r.ConfigStop = parent.ConfigStop
			}
			if r.Features == nil {
				r.Features = parent.Features
			}
			r.FileDenylist = parent.FileDenylist
		}
	}
	if e.CopyScriptFrom != nil {
		var parent models.Egg
		if err := db.GetContext(ctx, &parent, "SELECT * FROM eggs WHERE id = ?", *e.CopyScriptFrom); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		} else if err == nil {
			if e.ScriptInstall == nil {
				r.ScriptInstall = parent.ScriptInstall
			}
			r.ScriptEntry = parent.ScriptEntry
			r.ScriptContainer = parent.ScriptContainer
		}
	}
	return r, nil
}
