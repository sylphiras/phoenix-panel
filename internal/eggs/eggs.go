// Package eggs imports and updates eggs from Pterodactyl egg files
// (EggImporterService, EggUpdateImporterService) and seeds the default
// nests and eggs Pterodactyl ships.
package eggs

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
)

// Parse is EggParserService::handle and convertToV2: it reads an egg file
// (PTDL_v1 or PTDL_v2), keeping key order so docker_images stay in file order.
func Parse(raw []byte) (map[string]any, error) {
	dec, err := orderedmap.DecodeObjects(raw)
	om, _ := dec.(*orderedmap.Map)
	if err != nil || om == nil {
		return nil, api.Display("InvalidFileUploadException", "The selected file is not valid and cannot be imported.")
	}
	parsed := obj(om)
	version, _ := get(parsed, "meta.version").(string)
	if version != "PTDL_v1" && version != "PTDL_v2" {
		return nil, api.Display("InvalidFileUploadException", "The JSON file provided is not in a format that can be recognized.")
	}
	if version == "PTDL_v1" {
		images := []any{}
		if list, ok := parsed["images"].([]any); ok {
			images = list
		} else if img, ok := parsed["image"]; ok && img != nil {
			images = []any{img}
		} else {
			images = []any{"nil"}
		}
		delete(parsed, "images")
		delete(parsed, "image")
		di := orderedmap.New()
		for _, img := range images {
			s := fmt.Sprint(img)
			di.Set(s, s)
		}
		parsed["docker_images"] = di
	}
	return parsed, nil
}

// obj returns an object's fields; ordered maps are flattened one level.
func obj(v any) map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return t
	case *orderedmap.Map:
		m := make(map[string]any, t.Len())
		for _, k := range t.Keys() {
			m[k], _ = t.Get(k)
		}
		return m
	}
	return nil
}

// get is Arr::get with a dotted path.
func get(m map[string]any, path string) any {
	var cur any = m
	for _, p := range strings.Split(path, ".") {
		mm := obj(cur)
		if mm == nil {
			return nil
		}
		cur = mm[p]
	}
	return cur
}

// textValue stores a scalar as text, or JSON-encodes a structure.
func textValue(v any) any {
	switch t := v.(type) {
	case nil:
		return nil
	case string:
		return t
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// fillFromParsed is EggParserService::fillFromParsed.
func fillFromParsed(parsed map[string]any) map[string]any {
	denylist := []any{}
	if list, ok := parsed["file_denylist"].([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); v != nil && (!ok || s != "") {
				denylist = append(denylist, v)
			}
		}
	}
	jsonCol := func(v any) any {
		if v == nil {
			return nil
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	denyJSON, _ := json.Marshal(denylist)
	entry, container := get(parsed, "scripts.installation.entrypoint"), get(parsed, "scripts.installation.container")
	if entry == nil {
		entry = "ash"
	}
	if container == nil {
		container = "alpine:3.4"
	}
	return map[string]any{
		"name":             textValue(parsed["name"]),
		"description":      textValue(parsed["description"]),
		"features":         jsonCol(parsed["features"]),
		"docker_images":    jsonCol(parsed["docker_images"]),
		"file_denylist":    string(denyJSON),
		"update_url":       textValue(get(parsed, "meta.update_url")),
		"config_files":     textValue(get(parsed, "config.files")),
		"config_startup":   textValue(get(parsed, "config.startup")),
		"config_logs":      textValue(get(parsed, "config.logs")),
		"config_stop":      textValue(get(parsed, "config.stop")),
		"startup":          textValue(parsed["startup"]),
		"script_install":   textValue(get(parsed, "scripts.installation.script")),
		"script_entry":     textValue(entry),
		"script_container": textValue(container),
	}
}

func variableRow(v any) map[string]any {
	m := obj(v)
	str := func(k string) string {
		if s, ok := m[k].(string); ok {
			return s
		}
		if m[k] == nil {
			return ""
		}
		return fmt.Sprint(m[k])
	}
	b := func(k string) bool {
		switch t := m[k].(type) {
		case bool:
			return t
		case float64:
			return t != 0
		case string:
			return t == "1" || t == "true"
		}
		return false
	}
	return map[string]any{
		"name": str("name"), "description": str("description"), "env_variable": str("env_variable"),
		"default_value": str("default_value"), "user_viewable": b("user_viewable"), "user_editable": b("user_editable"),
		"rules": str("rules"),
	}
}

// Import is EggImporterService: it creates an egg and its variables in nest.
func Import(ctx context.Context, tx *sqlx.Tx, nestID uint32, parsed map[string]any) (int64, error) {
	vals := fillFromParsed(parsed)
	now := time.Now()
	author := textValue(parsed["author"])
	if author == nil {
		author = ""
	}
	vals["uuid"], vals["nest_id"], vals["author"] = uuid.NewString(), nestID, author
	vals["copy_script_from"], vals["created_at"], vals["updated_at"] = nil, now, now
	q, args := insertSQL("eggs", vals)
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if err := insertVariables(ctx, tx, uint32(id), parsed["variables"], now); err != nil {
		return 0, err
	}
	return id, nil
}

// Update is EggUpdateImporterService: it replaces an egg's settings and
// scripts, updates or creates its variables, and deletes variables the file
// no longer has.
func Update(ctx context.Context, tx *sqlx.Tx, eggID uint32, parsed map[string]any) error {
	now := time.Now()
	vals := fillFromParsed(parsed)
	vals["updated_at"] = now
	q, args := updateSQL("eggs", vals, eggID)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return err
	}
	vars, _ := parsed["variables"].([]any)
	imported := []any{}
	for _, v := range vars {
		row := variableRow(v)
		env := row["env_variable"]
		imported = append(imported, env)
		var id uint32
		err := tx.GetContext(ctx, &id, "SELECT id FROM egg_variables WHERE egg_id = ? AND env_variable = ? LIMIT 1", eggID, env)
		if err == nil {
			delete(row, "env_variable")
			row["updated_at"] = now
			q, args := updateSQL("egg_variables", row, id)
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return err
			}
			continue
		}
		row["egg_id"], row["created_at"], row["updated_at"] = eggID, now, now
		q, args := insertSQL("egg_variables", row)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	sel := "SELECT id FROM egg_variables WHERE egg_id = ?"
	selArgs := []any{eggID}
	if len(imported) > 0 {
		sel += " AND env_variable NOT IN (" + placeholders(len(imported)) + ")"
		selArgs = append(selArgs, imported...)
	}
	var gone []uint32
	if err := tx.SelectContext(ctx, &gone, sel, selArgs...); err != nil {
		return err
	}
	for _, id := range gone {
		if _, err := tx.ExecContext(ctx, "DELETE FROM server_variables WHERE variable_id = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM egg_variables WHERE id = ?", id); err != nil {
			return err
		}
	}
	return nil
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func insertSQL(table string, vals map[string]any) (string, []any) {
	cols := make([]string, 0, len(vals))
	for k := range vals {
		cols = append(cols, k)
	}
	slices.Sort(cols)
	args := make([]any, len(cols))
	for i, c := range cols {
		args[i] = vals[c]
		cols[i] = "`" + c + "`"
	}
	return "INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ") VALUES (" + placeholders(len(cols)) + ")", args
}

func updateSQL(table string, vals map[string]any, id uint32) (string, []any) {
	cols := make([]string, 0, len(vals))
	for k := range vals {
		cols = append(cols, k)
	}
	slices.Sort(cols)
	args := make([]any, 0, len(cols)+1)
	sets := make([]string, len(cols))
	for i, c := range cols {
		sets[i] = "`" + c + "` = ?"
		args = append(args, vals[c])
	}
	return "UPDATE " + table + " SET " + strings.Join(sets, ", ") + " WHERE id = ?", append(args, id)
}

func insertVariables(ctx context.Context, tx *sqlx.Tx, eggID uint32, list any, now time.Time) error {
	vars, _ := list.([]any)
	for _, v := range vars {
		row := variableRow(v)
		row["egg_id"], row["created_at"], row["updated_at"] = eggID, now, now
		q, args := insertSQL("egg_variables", row)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return nil
}
