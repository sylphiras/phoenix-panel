// Package orderedmap is a JSON object that keeps key order, used where PHP
// associative arrays are serialized and their order is visible to clients.
package orderedmap

import (
	"bytes"
	"encoding/json"
	"errors"
)

// Map is an insertion-ordered map with string keys.
type Map struct {
	keys   []string
	values map[string]any
}

// New creates an empty Map.
func New() *Map { return &Map{values: map[string]any{}} }

// Set adds or replaces a key, keeping its original position.
func (m *Map) Set(k string, v any) {
	if _, ok := m.values[k]; !ok {
		m.keys = append(m.keys, k)
	}
	m.values[k] = v
}

// Get returns a value.
func (m *Map) Get(k string) (any, bool) { v, ok := m.values[k]; return v, ok }

// Keys returns the keys in order.
func (m *Map) Keys() []string { return m.keys }

// Len returns the number of keys.
func (m *Map) Len() int { return len(m.keys) }

// MarshalJSON implements json.Marshaler. An empty map is "[]", like PHP.
func (m *Map) MarshalJSON() ([]byte, error) {
	if m == nil || len(m.keys) == 0 {
		return []byte("[]"), nil
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range m.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		buf.Write(kb)
		buf.WriteByte(':')
		var vb bytes.Buffer
		enc := json.NewEncoder(&vb)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(m.values[k]); err != nil {
			return nil, err
		}
		buf.Write(bytes.TrimRight(vb.Bytes(), "\n"))
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON implements json.Unmarshaler for a JSON object.
func (m *Map) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return errors.New("orderedmap: not an object")
	}
	if m.values == nil {
		m.values = map[string]any{}
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		k := kt.(string)
		var v any
		if err := dec.Decode(&v); err != nil {
			return err
		}
		m.Set(k, v)
	}
	return nil
}
