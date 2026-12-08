package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
)

// Rules maps fields to Laravel-style rule lists. Field order matters for
// the order of errors, so use a slice.
type Rules []FieldRules

// FieldRules is the rules of one field, e.g. {"email", "required|email"}.
// Extra holds rules that cannot be written as strings (unique ignoring a
// row, custom rules).
type FieldRules struct {
	Field string
	Rules string
	Extra []Rule
}

// Rule is a custom validation rule.
type Rule interface {
	// Name is the rule code reported in the error's meta.rule.
	Name() string
	// Implicit rules run even when the value is empty.
	Implicit() bool
	// Validate returns a message (with :attribute) or "" when valid.
	Validate(ctx context.Context, v *Validator, field string, value any) (string, error)
}

// Validator reproduces the parts of Laravel's validator Pterodactyl uses,
// including its English messages.
type Validator struct {
	DB *sqlx.DB
	// Attributes renames fields in messages (FormRequest::attributes()).
	Attributes map[string]string
	// Messages overrides messages per "field.rule".
	Messages map[string]string

	errs []ErrorObject
	data Input
	// implicit maps fields expanded from a "*" rule to that rule's pattern.
	implicit map[string]string
}

// Validate checks input against rules. It returns a 422 *Error listing every
// failure, or nil.
func (v *Validator) Validate(ctx context.Context, in Input, rules Rules) error {
	v.data = in
	v.errs = nil
	v.implicit = map[string]string{}
	for _, fr := range rules {
		for _, m := range Lookup(map[string]any(in), fr.Field) {
			if strings.Contains(fr.Field, "*") {
				v.implicit[m.Path] = fr.Field
			}
			sub := FieldRules{Field: m.Path, Rules: fr.Rules, Extra: fr.Extra}
			if err := v.field(ctx, sub, m.Value, m.Present); err != nil {
				return err
			}
		}
	}
	if len(v.errs) > 0 {
		return &Error{Status: http.StatusUnprocessableEntity, Code: "ValidationException", Detail: v.errs[0].Detail, Extra: v.errs}
	}
	return nil
}

// Match is one concrete value of a (possibly wildcard) dotted path.
type Match struct {
	Path    string
	Value   any
	Present bool
}

// Lookup resolves "a.b", "a.*" and "a.*.b" paths against nested input, as
// Laravel's validator does with data_get. A wildcard over a missing array
// matches nothing.
func Lookup(data any, path string) []Match {
	parts := strings.Split(path, ".")
	var walk func(cur any, present bool, i int, prefix string) []Match
	walk = func(cur any, present bool, i int, prefix string) []Match {
		if i == len(parts) {
			return []Match{{Path: prefix, Value: cur, Present: present}}
		}
		join := func(k string) string {
			if prefix == "" {
				return k
			}
			return prefix + "." + k
		}
		p := parts[i]
		if p == "*" {
			var out []Match
			switch t := cur.(type) {
			case []any:
				for idx, item := range t {
					out = append(out, walk(item, true, i+1, join(fmt.Sprint(idx)))...)
				}
			case map[string]any:
				for _, k := range SortedKeys(t) {
					out = append(out, walk(t[k], true, i+1, join(k))...)
				}
			case Input:
				for _, k := range SortedKeys(t) {
					out = append(out, walk(t[k], true, i+1, join(k))...)
				}
			}
			return out
		}
		var next any
		ok := false
		switch t := cur.(type) {
		case map[string]any:
			next, ok = t[p]
		case Input:
			next, ok = t[p]
		case []any:
			if idx, err := strconv.Atoi(p); err == nil && idx >= 0 && idx < len(t) {
				next, ok = t[idx], true
			}
		}
		return walk(next, present && ok, i+1, join(p))
	}
	return walk(data, true, 0, "")
}

// Get returns the value at a dotted path.
func (in Input) Get(path string) (any, bool) {
	m := Lookup(map[string]any(in), path)
	if len(m) == 0 {
		return nil, false
	}
	return m[0].Value, m[0].Present
}

// Validated returns only the input keys that have rules and are present,
// like FormRequest::validated().
func Validated(in Input, rules Rules) Input {
	out := Input{}
	for _, fr := range rules {
		if strings.Contains(fr.Field, ".") {
			continue
		}
		if val, ok := in[fr.Field]; ok {
			out[fr.Field] = val
		}
	}
	return out
}

type parsedRule struct {
	name   string
	params []string
	custom Rule
}

var implicit = map[string]bool{"required": true, "filled": true, "present": true, "accepted": true, "required_with": true, "required_without": true, "required_if": true, "required_unless": true}

func parseRules(s string) []parsedRule {
	var out []parsedRule
	if s == "" {
		return out
	}
	// regex patterns may contain "|", so split carefully.
	parts := splitRules(s)
	for _, p := range parts {
		name, args, _ := strings.Cut(p, ":")
		pr := parsedRule{name: name}
		if args != "" {
			if name == "regex" || name == "not_regex" {
				pr.params = []string{args}
			} else {
				pr.params = strings.Split(args, ",")
			}
		}
		out = append(out, pr)
	}
	return out
}

func splitRules(s string) []string {
	var out []string
	for s != "" {
		if strings.HasPrefix(s, "regex:") || strings.HasPrefix(s, "not_regex:") {
			// regex:/.../flags runs until the closing delimiter.
			start := strings.Index(s, ":") + 1
			if start < len(s) {
				delim := s[start]
				end := strings.LastIndexByte(s, delim)
				rest := s[end+1:]
				flagEnd := strings.IndexByte(rest, '|')
				if flagEnd < 0 {
					out = append(out, s)
					return out
				}
				out = append(out, s[:end+1+flagEnd])
				s = rest[flagEnd+1:]
				continue
			}
		}
		i := strings.IndexByte(s, '|')
		if i < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:i])
		s = s[i+1:]
	}
	return out
}

func has(rules []parsedRule, names ...string) bool {
	for _, r := range rules {
		for _, n := range names {
			if r.name == n {
				return true
			}
		}
	}
	return false
}

func (v *Validator) field(ctx context.Context, fr FieldRules, val any, present bool) error {
	rules := parseRules(fr.Rules)
	for _, c := range fr.Extra {
		rules = append(rules, parsedRule{name: c.Name(), custom: c})
	}
	if has(rules, "sometimes") && !present {
		return nil
	}
	failedImplicit := false
	bail := has(rules, "bail")
	for _, r := range rules {
		if r.name == "sometimes" || r.name == "nullable" || r.name == "bail" {
			continue
		}
		isImplicit := implicit[r.name] || (r.custom != nil && r.custom.Implicit())
		if !isImplicit {
			if !present || isEmptyString(val) {
				continue
			}
			if val == nil && has(rules, "nullable") {
				continue
			}
		}
		var msg string
		if r.custom != nil {
			m, err := r.custom.Validate(ctx, v, fr.Field, val)
			if err != nil {
				return err
			}
			msg = m
		} else {
			m, err := v.check(ctx, fr.Field, r, rules, val, present)
			if err != nil {
				return err
			}
			msg = m
		}
		if msg != "" {
			if custom, ok := v.Messages[fr.Field+"."+r.name]; ok {
				msg = custom
			}
			v.fail(fr.Field, r.name, msg)
			if isImplicit || bail {
				failedImplicit = true
			}
		}
		if failedImplicit {
			break
		}
	}
	return nil
}

func (v *Validator) fail(field, rule, msg string) {
	msg = strings.ReplaceAll(msg, ":attribute", v.attr(field))
	v.errs = append(v.errs, ErrorObject{
		Code:   "ValidationException",
		Status: "422",
		Detail: msg,
		Meta:   ValidationMeta{SourceField: field, Rule: rule},
	})
}

func (v *Validator) attr(field string) string {
	if a, ok := v.Attributes[field]; ok {
		return a
	}
	// Laravel shows attributes expanded from wildcard rules as they are.
	if primary, ok := v.implicit[field]; ok {
		if a, ok := v.Attributes[primary]; ok {
			return a
		}
		return field
	}
	return strings.ReplaceAll(field, "_", " ")
}

func isEmptyString(val any) bool {
	s, ok := val.(string)
	return ok && strings.TrimSpace(s) == ""
}

func isEmpty(val any) bool {
	switch t := val.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(t) == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

// sizeOf mirrors Validator::getSize.
func sizeOf(val any, rules []parsedRule) (float64, string) {
	if has(rules, "numeric", "integer") {
		if f, ok := toFloat(val); ok {
			return f, "numeric"
		}
	}
	switch t := val.(type) {
	case []any:
		return float64(len(t)), "array"
	case map[string]any:
		return float64(len(t)), "array"
	case string:
		return float64(utf8.RuneCountInString(t)), "string"
	case json.Number:
		return float64(utf8.RuneCountInString(t.String())), "string"
	case bool:
		if t {
			return 1, "string"
		}
		return 0, "string"
	}
	return 0, "string"
}

func toFloat(val any) (float64, bool) {
	switch t := val.(type) {
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case float64:
		return t, true
	}
	return 0, false
}

func isInteger(val any) bool {
	switch t := val.(type) {
	case json.Number:
		if _, err := strconv.ParseInt(t.String(), 10, 64); err == nil {
			return true
		}
		f, err := t.Float64()
		return err == nil && f == float64(int64(f))
	case string:
		s := strings.TrimSpace(t)
		_, err := strconv.ParseInt(strings.TrimPrefix(s, "+"), 10, 64)
		return err == nil
	case int, int64:
		return true
	case bool:
		return t
	}
	return false
}

func scalarString(val any) (string, bool) {
	switch t := val.(type) {
	case string:
		return t, true
	case json.Number:
		return t.String(), true
	case bool:
		if t {
			return "1", true
		}
		return "", true
	}
	return "", false
}

var sizeMessages = map[string]map[string]string{
	"between": {"numeric": "The :attribute must be between :min and :max.", "string": "The :attribute must be between :min and :max characters.", "array": "The :attribute must have between :min and :max items."},
	"max":     {"numeric": "The :attribute may not be greater than :max.", "string": "The :attribute may not be greater than :max characters.", "array": "The :attribute may not have more than :max items."},
	"min":     {"numeric": "The :attribute must be at least :min.", "string": "The :attribute must be at least :min characters.", "array": "The :attribute must have at least :min items."},
	"size":    {"numeric": "The :attribute must be :size.", "string": "The :attribute must be :size characters.", "array": "The :attribute must contain :size items."},
}

var regexCache sync.Map // string -> *regexp.Regexp

// phpRegex converts a PCRE pattern like /^abc$/i to Go syntax.
func phpRegex(p string) (*regexp.Regexp, error) {
	if re, ok := regexCache.Load(p); ok {
		return re.(*regexp.Regexp), nil
	}
	if len(p) < 2 {
		return nil, fmt.Errorf("invalid regex %q", p)
	}
	delim := p[0]
	end := strings.LastIndexByte(p, delim)
	body, flags := p[1:end], p[end+1:]
	prefix := ""
	for _, f := range flags {
		switch f {
		case 'i', 'm', 's':
			prefix += string(f)
		}
	}
	if prefix != "" {
		body = "(?" + prefix + ")" + body
	}
	re, err := regexp.Compile(body)
	if err != nil {
		return nil, err
	}
	regexCache.Store(p, re)
	return re, nil
}

func (v *Validator) check(ctx context.Context, field string, r parsedRule, rules []parsedRule, val any, present bool) (string, error) {
	switch r.name {
	case "required":
		if isEmpty(val) {
			return "The :attribute field is required.", nil
		}
	case "required_with":
		for _, other := range r.params {
			if o, ok := v.data.Get(other); ok && !isEmpty(o) {
				if isEmpty(val) {
					return strings.ReplaceAll("The :attribute field is required when :values is present.", ":values", strings.Join(r.params, " / ")), nil
				}
				break
			}
		}
	case "required_without":
		for _, other := range r.params {
			if o, ok := v.data.Get(other); !ok || isEmpty(o) {
				if isEmpty(val) {
					return strings.ReplaceAll("The :attribute field is required when :values is not present.", ":values", strings.Join(r.params, " / ")), nil
				}
				break
			}
		}
	case "required_unless":
		if len(r.params) > 0 {
			other, ok := v.data.Get(r.params[0])
			var otherS string
			strict := !ok || other == nil
			if b, isBool := other.(bool); isBool {
				strict = true
				otherS = strconv.FormatBool(b)
			} else if !strict {
				otherS, _ = scalarString(other)
			}
			if strict || !slices.Contains(r.params[1:], otherS) {
				if isEmpty(val) {
					msg := strings.ReplaceAll("The :attribute field is required unless :other is in :values.", ":values", strings.Join(r.params[1:], ", "))
					return strings.ReplaceAll(msg, ":other", v.attr(r.params[0])), nil
				}
			}
		}
	case "required_if":
		if len(r.params) > 0 {
			other, _ := v.data.Get(r.params[0])
			matched := false
			for _, want := range r.params[1:] {
				switch o := other.(type) {
				case bool:
					matched = (want == "true" && o) || (want == "false" && !o)
				case nil:
					matched = want == "null"
				default:
					if s, ok := scalarString(o); ok {
						if s == want {
							matched = true
						} else if a, okA := toFloat(o); okA {
							if b, err := strconv.ParseFloat(want, 64); err == nil && a == b {
								matched = true
							}
						}
					}
				}
				if matched {
					break
				}
			}
			if matched && isEmpty(val) {
				display := "empty"
				switch o := other.(type) {
				case bool:
					display = strconv.FormatBool(o)
				case nil:
				default:
					display, _ = scalarString(o)
				}
				msg := strings.ReplaceAll("The :attribute field is required when :other is :value.", ":value", display)
				return strings.ReplaceAll(msg, ":other", v.attr(r.params[0])), nil
			}
		}
	case "filled":
		if present && isEmpty(val) {
			return "The :attribute field is required.", nil
		}
	case "present":
		if !present {
			return "The :attribute field must be present.", nil
		}
	case "string":
		if _, ok := val.(string); !ok {
			return "The :attribute must be a string.", nil
		}
	case "array":
		switch val.(type) {
		case []any, map[string]any:
		default:
			return "The :attribute must be an array.", nil
		}
	case "boolean", "bool":
		switch t := val.(type) {
		case bool:
		case json.Number:
			if t.String() != "0" && t.String() != "1" {
				return "The :attribute field must be true or false.", nil
			}
		case string:
			if t != "0" && t != "1" {
				return "The :attribute field must be true or false.", nil
			}
		default:
			return "The :attribute field must be true or false.", nil
		}
	case "integer", "int":
		if !isInteger(val) {
			return "The :attribute must be an integer.", nil
		}
	case "numeric":
		if _, ok := toFloat(val); !ok {
			return "The :attribute must be a number.", nil
		}
	case "email":
		s, ok := val.(string)
		if !ok || !validEmail(s) {
			return "The :attribute must be a valid email address.", nil
		}
	case "ip":
		s, _ := val.(string)
		if net.ParseIP(s) == nil {
			return "The :attribute must be a valid IP address.", nil
		}
	case "json":
		s, ok := val.(string)
		if !ok || !json.Valid([]byte(s)) {
			return "The :attribute must be a valid JSON string.", nil
		}
	case "uuid":
		s, _ := val.(string)
		if !uuidRe.MatchString(s) {
			return "The :attribute field must be a valid UUID.", nil
		}
	case "regex", "not_regex":
		s, ok := scalarString(val)
		if !ok {
			if r.name == "not_regex" {
				return "The :attribute field format is invalid.", nil
			}
			return "The :attribute format is invalid.", nil
		}
		re, err := phpRegex(r.params[0])
		if err != nil {
			return "", err
		}
		if re.MatchString(s) == (r.name == "not_regex") {
			if r.name == "not_regex" {
				return "The :attribute field format is invalid.", nil
			}
			return "The :attribute format is invalid.", nil
		}
	case "in", "not_in":
		s, ok := scalarString(val)
		found := false
		if ok {
			for _, p := range r.params {
				if p == s {
					found = true
				}
			}
		}
		if found == (r.name == "not_in") {
			return "The selected :attribute is invalid.", nil
		}
	case "between", "min", "max", "size":
		size, kind := sizeOf(val, rules)
		nums := make([]float64, len(r.params))
		for i, p := range r.params {
			nums[i], _ = strconv.ParseFloat(p, 64)
		}
		bad := false
		switch r.name {
		case "between":
			bad = size < nums[0] || size > nums[1]
		case "min":
			bad = size < nums[0]
		case "max":
			bad = size > nums[0]
		case "size":
			bad = size != nums[0]
		}
		if kind == "numeric" {
			if _, ok := toFloat(val); !ok {
				bad = true
			}
		}
		if bad {
			msg := sizeMessages[r.name][kind]
			switch r.name {
			case "between":
				msg = strings.NewReplacer(":min", r.params[0], ":max", r.params[1]).Replace(msg)
			case "min":
				msg = strings.ReplaceAll(msg, ":min", r.params[0])
			case "max":
				msg = strings.ReplaceAll(msg, ":max", r.params[0])
			case "size":
				msg = strings.ReplaceAll(msg, ":size", r.params[0])
			}
			return msg, nil
		}
	case "exists":
		table, column := r.params[0], field
		if len(r.params) > 1 {
			column = r.params[1]
		}
		s, _ := scalarString(val)
		var n int
		if err := v.DB.GetContext(ctx, &n, fmt.Sprintf("SELECT COUNT(*) FROM `%s` WHERE `%s` = ?", table, column), s); err != nil {
			return "", err
		}
		if n == 0 {
			return "The selected :attribute is invalid.", nil
		}
	case "unique":
		table, column := r.params[0], field
		if len(r.params) > 1 && r.params[1] != "NULL" {
			column = r.params[1]
		}
		s, _ := scalarString(val)
		q := fmt.Sprintf("SELECT COUNT(*) FROM `%s` WHERE `%s` = ?", table, column)
		args := []any{s}
		if len(r.params) > 2 && r.params[2] != "NULL" {
			idCol := "id"
			if len(r.params) > 3 {
				idCol = r.params[3]
			}
			q += fmt.Sprintf(" AND `%s` <> ?", idCol)
			args = append(args, r.params[2])
		}
		var n int
		if err := v.DB.GetContext(ctx, &n, q, args...); err != nil {
			return "", err
		}
		if n > 0 {
			return "The :attribute has already been taken.", nil
		}
	case "date":
		s, _ := val.(string)
		if _, ok := ParseDate(s); !ok {
			return "The :attribute is not a valid date.", nil
		}
	case "url":
		s, _ := val.(string)
		if !urlRe.MatchString(s) {
			return "The :attribute format is invalid.", nil
		}
	case "alpha_dash":
		s, _ := scalarString(val)
		if !alphaDashRe.MatchString(s) {
			return "The :attribute may only contain letters, numbers, and dashes.", nil
		}
	case "different", "same":
		other := v.data[r.params[0]]
		eq := fmt.Sprint(other) == fmt.Sprint(val)
		if r.name == "different" && eq {
			return strings.ReplaceAll("The :attribute and :other must be different.", ":other", v.attr(r.params[0])), nil
		}
		if r.name == "same" && !eq {
			return strings.ReplaceAll("The :attribute and :other must match.", ":other", v.attr(r.params[0])), nil
		}
	case "confirmed":
		if fmt.Sprint(v.data[field+"_confirmation"]) != fmt.Sprint(val) {
			return "The :attribute confirmation does not match.", nil
		}
	case "alpha":
		s, _ := scalarString(val)
		if !alphaRe.MatchString(s) {
			return "The :attribute may only contain letters.", nil
		}
	case "alpha_num":
		s, _ := scalarString(val)
		if !alphaNumRe.MatchString(s) {
			return "The :attribute may only contain letters and numbers.", nil
		}
	case "digits", "digits_between":
		s, _ := scalarString(val)
		ok := s != "" && strings.Trim(s, "0123456789") == ""
		n := utf8.RuneCountInString(s)
		if r.name == "digits" {
			want, _ := strconv.Atoi(r.params[0])
			if !ok || n != want {
				return strings.ReplaceAll("The :attribute must be :digits digits.", ":digits", r.params[0]), nil
			}
		} else {
			lo, _ := strconv.Atoi(r.params[0])
			hi, _ := strconv.Atoi(r.params[1])
			if !ok || n < lo || n > hi {
				return strings.NewReplacer(":min", r.params[0], ":max", r.params[1]).Replace("The :attribute must be between :min and :max digits."), nil
			}
		}
	case "starts_with", "ends_with":
		s, _ := scalarString(val)
		for _, p := range r.params {
			if (r.name == "starts_with" && strings.HasPrefix(s, p)) || (r.name == "ends_with" && strings.HasSuffix(s, p)) {
				return "", nil
			}
		}
		word := "start"
		if r.name == "ends_with" {
			word = "end"
		}
		return "The :attribute field must " + word + " with one of the following: " + strings.Join(r.params, ", ") + ".", nil
	case "accepted":
		s, _ := scalarString(val)
		switch strings.ToLower(s) {
		case "yes", "on", "1", "true":
		default:
			if b, ok := val.(bool); !ok || !b {
				return "The :attribute must be accepted.", nil
			}
		}
	case "gt", "gte", "lt", "lte":
		f, ok := toFloat(val)
		limit, err := strconv.ParseFloat(r.params[0], 64)
		if err != nil {
			limit, _ = toFloat(v.data[r.params[0]])
		}
		bad := !ok
		switch r.name {
		case "gt":
			bad = bad || !(f > limit)
		case "gte":
			bad = bad || !(f >= limit)
		case "lt":
			bad = bad || !(f < limit)
		case "lte":
			bad = bad || !(f <= limit)
		}
		if bad {
			word := map[string]string{"gt": "greater than", "gte": "greater than or equal", "lt": "less than", "lte": "less than or equal"}[r.name]
			return "The :attribute must be " + word + " " + r.params[0] + ".", nil
		}
	default:
		// Unknown rules (for example in custom egg variables) are ignored
		// rather than failing the request.
		return "", nil
	}
	return "", nil
}

var (
	uuidRe      = regexp.MustCompile(`^[\da-fA-F]{8}-[\da-fA-F]{4}-[\da-fA-F]{4}-[\da-fA-F]{4}-[\da-fA-F]{12}$`)
	urlRe       = regexp.MustCompile(`^(?i)(https?|ftp)://[^\s/$.?#].[^\s]*$`)
	alphaDashRe = regexp.MustCompile(`^[\pL\pM\pN_-]+$`)
	alphaRe     = regexp.MustCompile(`^[\pL\pM]+$`)
	alphaNumRe  = regexp.MustCompile(`^[\pL\pM\pN]+$`)
)

func validEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || addr.Name != "" {
		return false
	}
	at := strings.LastIndexByte(s, '@')
	return at > 0 && at < len(s)-1
}

// SortedKeys is a helper for deterministic iteration.
func SortedKeys[M ~map[string]V, V any](m M) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// MergeValidation adds errors from a FormRequest "after" hook to the result
// of Validate. Errors are grouped by field in first-seen order, like
// Laravel's MessageBag.
func MergeValidation(err error, extra []ErrorObject) error {
	if len(extra) == 0 {
		return err
	}
	var errs []ErrorObject
	if err != nil {
		ve, ok := err.(*Error)
		if !ok || ve.Code != "ValidationException" {
			return err
		}
		errs = append(errs, ve.Objects()...)
	}
	field := func(o ErrorObject) string {
		if m, ok := o.Meta.(ValidationMeta); ok {
			return m.SourceField
		}
		return ""
	}
	for _, e := range extra {
		at := -1
		for i, o := range errs {
			if field(o) == field(e) {
				at = i
			}
		}
		if at < 0 {
			errs = append(errs, e)
		} else {
			errs = append(errs[:at+1], append([]ErrorObject{e}, errs[at+1:]...)...)
		}
	}
	return &Error{Status: http.StatusUnprocessableEntity, Code: "ValidationException", Detail: errs[0].Detail, Extra: errs}
}

// FuncRule is a custom rule from a function.
type FuncRule struct {
	RuleName   string
	IsImplicit bool
	Fn         func(ctx context.Context, field string, value any) (string, error)
}

func (f FuncRule) Name() string   { return f.RuleName }
func (f FuncRule) Implicit() bool { return f.IsImplicit }
func (f FuncRule) Validate(ctx context.Context, _ *Validator, field string, value any) (string, error) {
	return f.Fn(ctx, field, value)
}
