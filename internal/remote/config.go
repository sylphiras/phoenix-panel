package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
	"github.com/sylphiras/phoenix-panel/internal/servers"
)

// errPHP stands for a PHP TypeError or ErrorException upstream: the request
// fails with a generic 500.
var errPHP = errors.New("remote: egg configuration cannot be processed")

// serverData is what the configuration services read from a server and its
// relations.
type serverData struct {
	Server      *models.Server
	Egg         *models.Egg
	Resolved    *servers.ResolvedEgg
	Allocation  *models.Allocation
	Allocations []models.Allocation
	Mounts      []models.Mount
	Env         *orderedmap.Map
}

func loadServerData(ctx context.Context, db *sqlx.DB, s *models.Server) (*serverData, error) {
	d := &serverData{Server: s, Egg: &models.Egg{}, Allocation: &models.Allocation{}}
	if err := db.GetContext(ctx, d.Egg, "SELECT * FROM eggs WHERE id = ?", s.EggID); err != nil {
		return nil, err
	}
	var err error
	if d.Resolved, err = servers.ResolveEgg(ctx, db, d.Egg); err != nil {
		return nil, err
	}
	if err := db.GetContext(ctx, d.Allocation, "SELECT * FROM allocations WHERE id = ?", s.AllocationID); err != nil {
		return nil, err
	}
	if err := db.SelectContext(ctx, &d.Allocations, "SELECT * FROM allocations WHERE allocations.server_id = ? AND allocations.server_id IS NOT NULL", s.ID); err != nil {
		return nil, err
	}
	if err := db.SelectContext(ctx, &d.Mounts, `SELECT mounts.id, mounts.uuid, mounts.name, mounts.description, mounts.source, mounts.target, mounts.read_only, mounts.user_mountable
		FROM mounts INNER JOIN mount_server ON mounts.id = mount_server.mount_id WHERE mount_server.server_id = ?`, s.ID); err != nil {
		return nil, err
	}
	if d.Env, err = servers.Environment(ctx, db, s); err != nil {
		return nil, err
	}
	return d, nil
}

// portsByIP groups allocation ports by IP in first-seen order
// (Collection::groupBy('ip')->map->pluck('port')).
func portsByIP(allocs []models.Allocation, nodeID *uint32) any {
	m := orderedmap.New()
	for _, a := range allocs {
		if nodeID != nil && a.NodeID != *nodeID {
			continue
		}
		cur, _ := m.Get(a.IP)
		list, _ := cur.([]any)
		m.Set(a.IP, append(list, a.Port))
	}
	return m
}

func decodeJSON(raw models.JSON) any {
	if raw == nil {
		return nil
	}
	v, err := orderedmap.Decode(raw)
	if err != nil {
		return nil
	}
	return v
}

// currentFormat is ServerConfigurationStructureService::returnCurrentFormat.
func currentFormat(d *serverData) *orderedmap.Map {
	s := d.Server
	om := func(kv ...any) *orderedmap.Map {
		m := orderedmap.New()
		for i := 0; i < len(kv); i += 2 {
			m.Set(kv[i].(string), kv[i+1])
		}
		return m
	}
	mounts := make([]any, 0, len(d.Mounts))
	for _, mt := range d.Mounts {
		mounts = append(mounts, om("source", mt.Source, "target", mt.Target, "read_only", mt.ReadOnly))
	}
	nodeID := s.NodeID
	return om(
		"uuid", s.UUID,
		"meta", om("name", s.Name, "description", s.Description),
		"suspended", servers.IsSuspended(s),
		"environment", d.Env,
		"invocation", s.Startup,
		"skip_egg_scripts", s.SkipScripts,
		"build", om(
			"memory_limit", s.Memory,
			"swap", s.Swap,
			"io_weight", s.IO,
			"cpu_limit", s.CPU,
			"threads", s.Threads,
			"disk_space", s.Disk,
			"oom_disabled", s.OOMDisabled,
		),
		"container", om("image", s.Image, "oom_disabled", s.OOMDisabled, "requires_rebuild", false),
		"allocations", om(
			"force_outgoing_ip", d.Egg.ForceOutgoingIP,
			"default", om("ip", d.Allocation.IP, "port", d.Allocation.Port),
			"mappings", portsByIP(d.Allocations, &nodeID),
		),
		"mounts", mounts,
		"egg", om("id", d.Egg.UUID, "file_denylist", decodeJSON(d.Resolved.FileDenylist)),
	)
}

// legacyFormat is returnLegacyFormat, used only to resolve egg placeholders.
func legacyFormat(d *serverData) map[string]any {
	s := d.Server
	suspended := 0
	if servers.IsSuspended(s) {
		suspended = 1
	}
	var threads any
	if s.Threads != nil {
		threads = *s.Threads
	}
	return map[string]any{
		"uuid": s.UUID,
		"build": map[string]any{
			"default":      map[string]any{"ip": d.Allocation.IP, "port": int64(d.Allocation.Port)},
			"ports":        portsByIP(d.Allocations, nil),
			"env":          d.Env,
			"oom_disabled": s.OOMDisabled,
			"memory":       int64(s.Memory),
			"swap":         int64(s.Swap),
			"io":           int64(s.IO),
			"cpu":          int64(s.CPU),
			"threads":      threads,
			"disk":         int64(s.Disk),
			"image":        s.Image,
		},
		"service":   map[string]any{"egg": d.Egg.UUID, "skip_scripts": s.SkipScripts},
		"rebuild":   false,
		"suspended": int64(suspended),
	}
}

// arrGet is Laravel's Arr::get with a ” default.
func arrGet(data any, key string) any {
	lookup := func(c any, k string) (any, bool) {
		switch t := c.(type) {
		case map[string]any:
			v, ok := t[k]
			return v, ok
		case *orderedmap.Map:
			return t.Get(k)
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(t) || strconv.Itoa(i) != k {
				return nil, false
			}
			return t[i], true
		}
		return nil, false
	}
	if v, ok := lookup(data, key); ok {
		return v
	}
	if !strings.Contains(key, ".") {
		return ""
	}
	cur := data
	for _, seg := range strings.Split(key, ".") {
		v, ok := lookup(cur, seg)
		if !ok {
			return ""
		}
		cur = v
	}
	return cur
}

// phpStringify converts a str_replace replacement the way PHP does. Arrays
// raise "Array to string conversion", which Laravel turns into a 500.
func phpStringify(v any) (string, error) {
	switch t := v.(type) {
	case nil:
		return "", nil
	case string:
		return t, nil
	case *string:
		if t == nil {
			return "", nil
		}
		return *t, nil
	case bool:
		if t {
			return "1", nil
		}
		return "", nil
	case int64:
		return strconv.FormatInt(t, 10), nil
	case uint32:
		return strconv.FormatUint(uint64(t), 10), nil
	case *uint32:
		if t == nil {
			return "", nil
		}
		return strconv.FormatUint(uint64(*t), 10), nil
	case int:
		return strconv.Itoa(t), nil
	case json.Number:
		return t.String(), nil
	}
	return "", errPHP
}

var placeholderRe = regexp.MustCompile(`\{\{([\w.-]*)\}\}`)

// replaceLegacyModifiers is EggConfigurationService::replaceLegacyModifiers.
func replaceLegacyModifiers(key, value string) string {
	replace := key
	switch key {
	case "config.docker.interface":
		replace = "config.docker.network.interface"
	case "server.build.env.SERVER_MEMORY", "env.SERVER_MEMORY":
		replace = "server.build.memory"
	case "server.build.env.SERVER_IP", "env.SERVER_IP":
		replace = "server.build.default.ip"
	case "server.build.env.SERVER_PORT", "env.SERVER_PORT":
		replace = "server.build.default.port"
	}
	return strings.ReplaceAll(value, "{{"+key+"}}", "{{"+replace+"}}")
}

// matchAndReplaceKeys is EggConfigurationService::matchAndReplaceKeys.
// Non-string values are returned unchanged.
func matchAndReplaceKeys(value any, structure map[string]any) (any, error) {
	s, ok := value.(string)
	if !ok {
		return value, nil
	}
	for _, m := range placeholderRe.FindAllStringSubmatch(s, -1) {
		key := m[1]
		if !strings.HasPrefix(key, "server.") && !strings.HasPrefix(key, "env.") && !strings.HasPrefix(key, "config.") {
			continue
		}
		s = replaceLegacyModifiers(key, s)
		if strings.HasPrefix(key, "config.") {
			continue
		}
		var path string
		if strings.HasPrefix(key, "server.") {
			path = strings.TrimPrefix(key, "server.")
		} else {
			path = "build.env." + strings.TrimPrefix(key, "env.")
		}
		plucked, err := phpStringify(arrGet(structure, path))
		if err != nil {
			return nil, err
		}
		s = strings.ReplaceAll(s, "{{"+key+"}}", plucked)
	}
	return s, nil
}

type kv struct {
	key   any
	value any
}

// iterate is EggConfigurationService::iterate over a "find" block. It
// returns the entries in order; keys are strings for objects and ints for
// lists.
func iterate(data any, structure map[string]any) (any, error) {
	switch t := data.(type) {
	case *orderedmap.Map:
		out := orderedmap.New()
		out.Object = t.Object
		for _, k := range t.Keys() {
			v, _ := t.Get(k)
			nv, err := iterateValue(v, structure)
			if err != nil {
				return nil, err
			}
			out.Set(k, nv)
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, v := range t {
			nv, err := iterateValue(v, structure)
			if err != nil {
				return nil, err
			}
			out[i] = nv
		}
		return out, nil
	}
	return data, nil
}

func iterateValue(v any, structure map[string]any) (any, error) {
	switch v.(type) {
	case *orderedmap.Map, []any:
		return iterate(v, structure)
	}
	return matchAndReplaceKeys(v, structure)
}

func entries(v any) ([]kv, bool) {
	switch t := v.(type) {
	case *orderedmap.Map:
		out := make([]kv, 0, t.Len())
		for _, k := range t.Keys() {
			val, _ := t.Get(k)
			out = append(out, kv{k, val})
		}
		return out, true
	case []any:
		out := make([]kv, 0, len(t))
		for i, val := range t {
			out = append(out, kv{i, val})
		}
		return out, true
	}
	return nil, false
}

// replacePlaceholders is EggConfigurationService::replacePlaceholders.
func replacePlaceholders(d *serverData) ([]any, error) {
	if d.Resolved.ConfigFiles == nil {
		return nil, errPHP
	}
	decoded, err := orderedmap.DecodeObjects([]byte(*d.Resolved.ConfigFiles))
	if err != nil {
		return nil, errPHP
	}
	configs, ok := decoded.(*orderedmap.Map)
	if !ok {
		return nil, errPHP
	}
	structure := legacyFormat(d)
	response := []any{}
	for _, file := range configs.Keys() {
		raw, _ := configs.Get(file)
		data, ok := raw.(*orderedmap.Map)
		if !ok {
			continue
		}
		find, ok := data.Get("find")
		if !ok || find == nil {
			continue
		}
		appendMap := orderedmap.New()
		for _, k := range data.Keys() {
			v, _ := data.Get(k)
			appendMap.Set(k, v)
		}
		appendMap.Set("file", file)
		replace := []any{}

		iterated, err := iterate(find, structure)
		if err != nil {
			return nil, err
		}
		list, ok := entries(iterated)
		if !ok {
			// foreach over a scalar: a PHP warning, so a 500.
			return nil, errPHP
		}
		for _, e := range list {
			if obj, ok := e.value.(*orderedmap.Map); ok {
				for _, match := range obj.Keys() {
					with, _ := obj.Get(match)
					m := orderedmap.New()
					m.Set("match", e.key)
					m.Set("if_value", match)
					m.Set("replace_with", with)
					replace = append(replace, m)
				}
				continue
			}
			m := orderedmap.New()
			m.Set("match", e.key)
			m.Set("replace_with", e.value)
			replace = append(replace, m)
		}
		appendMap.Set("replace", replace)
		appendMap.Delete("find")
		response = append(response, appendMap)
	}
	return response, nil
}

// processConfiguration is EggConfigurationService::handle.
func processConfiguration(d *serverData) (*orderedmap.Map, error) {
	configs, err := replacePlaceholders(d)
	if err != nil {
		return nil, err
	}
	if d.Resolved.ConfigStartup == nil || d.Resolved.ConfigStop == nil {
		return nil, errPHP
	}
	startupRaw, err := orderedmap.Decode([]byte(*d.Resolved.ConfigStartup))
	if err != nil {
		return nil, errPHP
	}
	var done, strip any
	switch t := startupRaw.(type) {
	case *orderedmap.Map:
		done, _ = t.Get("done")
		strip, _ = t.Get("strip_ansi")
	case []any:
	default:
		return nil, errPHP
	}
	if s, ok := done.(string); ok {
		done = []any{s}
	}
	if strip == nil {
		strip = false
	}
	startup := orderedmap.New()
	startup.Set("done", done)
	startup.Set("user_interaction", []any{})
	startup.Set("strip_ansi", strip)

	stop := orderedmap.New()
	if s := *d.Resolved.ConfigStop; strings.HasPrefix(s, "^") {
		stop.Set("type", "signal")
		stop.Set("value", strings.ToUpper(s[1:]))
	} else {
		stop.Set("type", "command")
		stop.Set("value", s)
	}

	out := orderedmap.New()
	out.Set("startup", startup)
	out.Set("stop", stop)
	out.Set("configs", configs)
	return out, nil
}

// serverConfiguration returns {settings, process_configuration} for one
// server, with "uuid" first when withUUID is set (ServerConfigurationCollection).
func serverConfiguration(ctx context.Context, db *sqlx.DB, s *models.Server, withUUID bool) (*orderedmap.Map, error) {
	d, err := loadServerData(ctx, db, s)
	if err != nil {
		return nil, fmt.Errorf("load server %d: %w", s.ID, err)
	}
	proc, err := processConfiguration(d)
	if err != nil {
		return nil, err
	}
	out := orderedmap.New()
	if withUUID {
		out.Set("uuid", s.UUID)
	}
	out.Set("settings", currentFormat(d))
	out.Set("process_configuration", proc)
	return out, nil
}
