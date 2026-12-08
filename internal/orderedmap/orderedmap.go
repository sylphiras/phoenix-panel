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
	// Object makes an empty map encode as "{}" (a PHP stdClass) instead of "[]".
	Object bool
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
	if m == nil {
		return []byte("[]"), nil
	}
	if len(m.keys) == 0 {
		if m.Object {
			return []byte("{}"), nil
		}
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

// Decode parses JSON the way PHP's json_decode($s, true) does: objects keep
// their key order (as *Map, which re-encodes an empty object as "[]"), and
// numbers keep their literal form.
func Decode(b []byte) (any, error) { return decode(b, false) }

// DecodeObjects parses JSON the way json_decode($s) (without assoc) does:
// like Decode, but empty objects stay "{}".
func DecodeObjects(b []byte) (any, error) { return decode(b, true) }

func decode(b []byte, objects bool) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	v, err := decodeValue(dec, objects)
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("orderedmap: trailing data")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder, objects bool) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			m := New()
			m.Object = objects
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				v, err := decodeValue(dec, objects)
				if err != nil {
					return nil, err
				}
				m.Set(kt.(string), v)
			}
			_, err := dec.Token()
			return m, err
		case '[':
			list := []any{}
			for dec.More() {
				v, err := decodeValue(dec, objects)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			_, err := dec.Token()
			return list, err
		}
		return nil, errors.New("orderedmap: unexpected delimiter")
	default:
		return t, nil
	}
}

// Delete removes a key.
func (m *Map) Delete(k string) {
	if _, ok := m.values[k]; !ok {
		return
	}
	delete(m.values, k)
	for i, key := range m.keys {
		if key == k {
			m.keys = append(m.keys[:i:i], m.keys[i+1:]...)
			break
		}
	}
}
