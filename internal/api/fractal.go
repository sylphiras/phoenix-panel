package api

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Item is a Fractal item serialized with Pterodactyl's serializer:
//
//	{"object":"user","attributes":{...,"relationships":{...}}}
//
// Included relationships are merged into the attributes object, exactly as
// Pterodactyl's PterodactylSerializer::mergeIncludes does.
type Item struct {
	Object        *string
	Attributes    any
	Relationships []Relationship
	Meta          map[string]any
}

// Relationship is one included resource: an Item, a List or Null.
type Relationship struct {
	Name  string
	Value any
}

// List is a Fractal collection: {"object":"list","data":[...],"meta":{...}}.
type List struct {
	Data []Item
	Meta map[string]any
}

// Null is Fractal's null resource.
type Null struct{}

// NewItem creates an item with an object name.
func NewItem(object string, attributes any) Item {
	return Item{Object: &object, Attributes: attributes}
}

// With adds an included relationship.
func (i *Item) With(name string, value any) {
	i.Relationships = append(i.Relationships, Relationship{Name: name, Value: value})
}

// MarshalJSON implements json.Marshaler.
func (i Item) MarshalJSON() ([]byte, error) {
	attrs, err := marshal(i.Attributes)
	if err != nil {
		return nil, err
	}
	if len(i.Relationships) > 0 {
		var rel bytes.Buffer
		rel.WriteByte('{')
		for n, r := range i.Relationships {
			if n > 0 {
				rel.WriteByte(',')
			}
			k, _ := marshal(r.Name)
			v, err := marshal(r.Value)
			if err != nil {
				return nil, err
			}
			rel.Write(k)
			rel.WriteByte(':')
			rel.Write(v)
		}
		rel.WriteByte('}')
		attrs = mergeKey(attrs, "relationships", rel.Bytes())
	}

	var buf bytes.Buffer
	buf.WriteString(`{"object":`)
	obj, _ := marshal(i.Object)
	buf.Write(obj)
	buf.WriteString(`,"attributes":`)
	buf.Write(attrs)
	if len(i.Meta) > 0 {
		m, err := marshal(i.Meta)
		if err != nil {
			return nil, err
		}
		buf.WriteString(`,"meta":`)
		buf.Write(m)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// MarshalJSON implements json.Marshaler.
func (l List) MarshalJSON() ([]byte, error) {
	data := l.Data
	if data == nil {
		data = []Item{}
	}
	out := struct {
		Object string         `json:"object"`
		Data   []Item         `json:"data"`
		Meta   map[string]any `json:"meta,omitempty"`
	}{"list", data, l.Meta}
	return marshal(out)
}

// MarshalJSON implements json.Marshaler.
func (Null) MarshalJSON() ([]byte, error) {
	return []byte(`{"object":"null_resource","attributes":null}`), nil
}

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// mergeKey adds "key":value to a JSON object, replacing an empty array (PHP
// serializes an empty associative array as []).
func mergeKey(obj []byte, key string, value []byte) []byte {
	obj = bytes.TrimSpace(obj)
	if len(obj) < 2 || obj[0] != '{' {
		return obj
	}
	k, _ := marshal(key)
	var buf bytes.Buffer
	buf.Write(obj[:len(obj)-1])
	if len(bytes.TrimSpace(obj[1:len(obj)-1])) > 0 {
		buf.WriteByte(',')
	}
	buf.Write(k)
	buf.WriteByte(':')
	buf.Write(value)
	buf.WriteByte('}')
	return buf.Bytes()
}

// Includes is the parsed ?include= parameter, e.g. "servers.node,location".
// Fractal is limited to a recursion depth of 2 by Pterodactyl.
type Includes map[string]Includes

// ParseIncludes parses an include parameter.
func ParseIncludes(raw string) Includes {
	inc := Includes{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		segs := strings.Split(part, ".")
		if len(segs) > 2 {
			segs = segs[:2]
		}
		cur := inc
		for _, s := range segs {
			if s == "" {
				break
			}
			if cur[s] == nil {
				cur[s] = Includes{}
			}
			cur = cur[s]
		}
	}
	return inc
}

// Has reports whether name was requested.
func (i Includes) Has(name string) bool {
	_, ok := i[name]
	return ok
}

// Sub returns the nested includes of name.
func (i Includes) Sub(name string) Includes {
	if s, ok := i[name]; ok {
		return s
	}
	return Includes{}
}
