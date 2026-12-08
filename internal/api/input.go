package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
)

// Input is a request's input as Laravel sees it: the JSON body merged over
// the query string, with strings trimmed and empty strings turned into nil
// (Laravel's TrimStrings and ConvertEmptyStringsToNull middleware).
type Input map[string]any

// exceptTrim lists keys Laravel's TrimStrings leaves untouched.
var exceptTrim = map[string]bool{"current_password": true, "password": true, "password_confirmation": true}

// maxBody limits request bodies (Pterodactyl's post_max_size is large; file
// uploads go to Wings directly, so API bodies are small).
const maxBody = 8 << 20

// ReadInput parses the request input. A malformed JSON body is rejected the
// way Pterodactyl's IsValidJson middleware rejects it.
func ReadInput(r *http.Request) (Input, error) {
	in := Input{}
	for k, v := range r.URL.Query() {
		if len(v) > 0 && !strings.Contains(k, "[") {
			in[k] = v[len(v)-1]
		}
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		return nil, BadRequest("Unable to read the request body.")
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if len(bytes.TrimSpace(body)) > 0 && isJSON(r) {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		var parsed any
		if err := dec.Decode(&parsed); err != nil {
			return nil, BadRequest("The JSON data passed in the request appears to be malformed: Syntax error")
		}
		if obj, ok := parsed.(map[string]any); ok {
			for k, v := range obj {
				in[k] = v
			}
		}
	} else if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct == "application/x-www-form-urlencoded" {
		if err := r.ParseForm(); err == nil {
			for k, v := range r.PostForm {
				if len(v) > 0 {
					in[k] = v[len(v)-1]
				}
			}
		}
	}

	for k, v := range in {
		in[k] = clean(k, v)
	}
	return in, nil
}

func isJSON(r *http.Request) bool {
	ct := r.Header.Get("Content-Type")
	return strings.Contains(ct, "/json") || strings.Contains(ct, "+json")
}

func clean(key string, v any) any {
	switch t := v.(type) {
	case string:
		if !exceptTrim[key] {
			t = strings.TrimSpace(t)
		}
		if t == "" {
			return nil
		}
		return t
	case map[string]any:
		for k, vv := range t {
			t[k] = clean(k, vv)
		}
		return t
	case []any:
		for i, vv := range t {
			t[i] = clean("", vv)
		}
		return t
	}
	return v
}

// Has reports whether the key is present (even if nil).
func (in Input) Has(key string) bool {
	_, ok := in[key]
	return ok
}

// String returns the value as a string ("" if absent or not scalar).
func (in Input) String(key string) string {
	switch v := in[key].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		if v {
			return "1"
		}
		return ""
	}
	return ""
}

// StringPtr returns nil when the key is absent or null.
func (in Input) StringPtr(key string) *string {
	if in[key] == nil {
		return nil
	}
	s := in.String(key)
	return &s
}

// Int returns the value as an int (0 if not numeric).
func (in Input) Int(key string) int64 {
	switch v := in[key].(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
		if f, err := v.Float64(); err == nil {
			return int64(f)
		}
	case string:
		n := json.Number(strings.TrimSpace(v))
		if i, err := n.Int64(); err == nil {
			return i
		}
		if f, err := n.Float64(); err == nil {
			return int64(f)
		}
	case bool:
		if v {
			return 1
		}
	}
	return 0
}

// IntPtr returns nil when the key is absent or null.
func (in Input) IntPtr(key string) *int64 {
	if in[key] == nil {
		return nil
	}
	i := in.Int(key)
	return &i
}

// Bool interprets the value the way PHP casts to bool.
func (in Input) Bool(key string) bool {
	switch v := in[key].(type) {
	case bool:
		return v
	case json.Number:
		f, _ := v.Float64()
		return f != 0
	case string:
		return v != "" && v != "0" && v != "false"
	}
	return false
}

// Only returns a copy with just the given keys that are present.
func (in Input) Only(keys ...string) Input {
	out := Input{}
	for _, k := range keys {
		if v, ok := in[k]; ok {
			out[k] = v
		}
	}
	return out
}
