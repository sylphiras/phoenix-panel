package models

import (
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// tables maps each model to its Pterodactyl table.
var tables = map[string]any{
	"users":                 User{},
	"user_ssh_keys":         UserSSHKey{},
	"recovery_tokens":       RecoveryToken{},
	"api_keys":              APIKey{},
	"locations":             Location{},
	"nodes":                 Node{},
	"allocations":           Allocation{},
	"nests":                 Nest{},
	"eggs":                  Egg{},
	"egg_variables":         EggVariable{},
	"servers":               Server{},
	"server_variables":      ServerVariable{},
	"subusers":              Subuser{},
	"database_hosts":        DatabaseHost{},
	"databases":             Database{},
	"backups":               Backup{},
	"schedules":             Schedule{},
	"tasks":                 Task{},
	"mounts":                Mount{},
	"server_transfers":      ServerTransfer{},
	"activity_logs":         ActivityLog{},
	"activity_log_subjects": ActivityLogSubject{},
	"settings":              Setting{},
}

// TestModelsMatchSchema checks that every model has exactly the columns of
// its table in the Pterodactyl baseline schema, so a drift is caught early.
func TestModelsMatchSchema(t *testing.T) {
	raw, err := os.ReadFile("../database/migrations/0001_pterodactyl_baseline.sql")
	if err != nil {
		t.Fatal(err)
	}
	schema := parseSchema(string(raw))
	if len(schema) != 35 {
		t.Fatalf("expected 35 tables in the baseline schema, parsed %d", len(schema))
	}

	for table, model := range tables {
		cols, ok := schema[table]
		if !ok {
			t.Errorf("table %s not in schema", table)
			continue
		}
		var fields []string
		rt := reflect.TypeOf(model)
		for i := 0; i < rt.NumField(); i++ {
			fields = append(fields, rt.Field(i).Tag.Get("db"))
		}
		sort.Strings(fields)
		sort.Strings(cols)
		if !reflect.DeepEqual(fields, cols) {
			t.Errorf("%s: model columns %v\n schema columns %v", table, fields, cols)
		}
	}
}

var (
	createRe = regexp.MustCompile("(?m)^CREATE TABLE IF NOT EXISTS `([a-z_]+)` \\(")
	columnRe = regexp.MustCompile("^  `([A-Za-z_]+)` ")
)

func parseSchema(sql string) map[string][]string {
	out := map[string][]string{}
	var current string
	for _, line := range strings.Split(sql, "\n") {
		if m := createRe.FindStringSubmatch(line); m != nil {
			current = m[1]
			continue
		}
		if strings.HasPrefix(line, ")") {
			current = ""
			continue
		}
		if current == "" {
			continue
		}
		if m := columnRe.FindStringSubmatch(line); m != nil {
			out[current] = append(out[current], m[1])
		}
	}
	return out
}
