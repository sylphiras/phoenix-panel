package remote

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
)

// phpJSONEncode is json_encode() with PHP's default flags: slashes and
// non-ASCII characters are escaped, and decoded numbers are written the way
// PHP writes ints and floats.
func phpJSONEncode(v any) (string, error) {
	var b bytes.Buffer
	if err := phpEncode(&b, v); err != nil {
		return "", err
	}
	return b.String(), nil
}

func phpEncode(b *bytes.Buffer, v any) error {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if t {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		phpString(b, t)
	case json.Number:
		b.WriteString(phpNumber(t))
	case int:
		b.WriteString(strconv.Itoa(t))
	case int64:
		b.WriteString(strconv.FormatInt(t, 10))
	case float64:
		b.WriteString(phpFloat(t))
	case []any:
		b.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := phpEncode(b, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case *orderedmap.Map:
		if t.Len() == 0 {
			if t.Object {
				b.WriteString("{}")
			} else {
				b.WriteString("[]")
			}
			return nil
		}
		if isList(t) {
			b.WriteByte('[')
			for i, k := range t.Keys() {
				if i > 0 {
					b.WriteByte(',')
				}
				e, _ := t.Get(k)
				if err := phpEncode(b, e); err != nil {
					return err
				}
			}
			b.WriteByte(']')
			return nil
		}
		b.WriteByte('{')
		for i, k := range t.Keys() {
			if i > 0 {
				b.WriteByte(',')
			}
			phpString(b, k)
			b.WriteByte(':')
			e, _ := t.Get(k)
			if err := phpEncode(b, e); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		return fmt.Errorf("phpjson: unsupported type %T", v)
	}
	return nil
}

// isList reports whether a decoded associative array has keys 0..n-1 in
// order, which PHP encodes as a JSON list.
func isList(m *orderedmap.Map) bool {
	if m.Object {
		return false
	}
	for i, k := range m.Keys() {
		if k != strconv.Itoa(i) {
			return false
		}
	}
	return true
}

func phpString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '/':
			b.WriteString(`\/`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			switch {
			case r < 0x20:
				fmt.Fprintf(b, `\u%04x`, r)
			case r < 0x80:
				b.WriteRune(r)
			case r > 0xFFFF:
				r1, r2 := utf16.EncodeRune(r)
				fmt.Fprintf(b, `\u%04x\u%04x`, r1, r2)
			default:
				fmt.Fprintf(b, `\u%04x`, r)
			}
		}
	}
	b.WriteByte('"')
}

func phpNumber(n json.Number) string {
	s := n.String()
	if !strings.ContainsAny(s, ".eE") {
		if _, err := strconv.ParseInt(s, 10, 64); err == nil {
			return s
		}
	}
	f, _ := strconv.ParseFloat(s, 64)
	return phpFloat(f)
}

// phpFloat writes a float the way json_encode does (serialize_precision -1).
func phpFloat(f float64) string {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return "0"
	}
	if f == 0 {
		if math.Signbit(f) {
			return "-0"
		}
		return "0"
	}
	e := strconv.FormatFloat(f, 'e', -1, 64)
	mant, expS, _ := strings.Cut(e, "e")
	exp, _ := strconv.Atoi(expS)
	decpt := exp + 1
	if decpt < -3 || decpt > 17 {
		neg := strings.HasPrefix(mant, "-")
		mant = strings.TrimPrefix(mant, "-")
		if !strings.Contains(mant, ".") {
			mant += ".0"
		}
		sign := "+"
		if exp < 0 {
			sign = "-"
			exp = -exp
		}
		out := mant + "e" + sign + strconv.Itoa(exp)
		if neg {
			out = "-" + out
		}
		return out
	}
	// Without JSON_PRESERVE_ZERO_FRACTION, 1.0 is written as 1.
	return strconv.FormatFloat(f, 'f', -1, 64)
}
