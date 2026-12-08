package orderedmap

import (
	"encoding/json"
	"testing"
)

func TestDecodeKeepsOrderAndPHPEmpties(t *testing.T) {
	in := `{"z":1,"a":{"y":[1,2.50],"b":{}},"m":"x"}`
	cases := map[string]struct {
		fn   func([]byte) (any, error)
		want string
	}{
		"assoc":   {Decode, `{"z":1,"a":{"y":[1,2.50],"b":[]},"m":"x"}`},
		"objects": {DecodeObjects, `{"z":1,"a":{"y":[1,2.50],"b":{}},"m":"x"}`},
	}
	for name, c := range cases {
		v, err := c.fn([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(v)
		if string(out) != c.want {
			t.Errorf("%s: got %s want %s", name, out, c.want)
		}
	}
}

func TestMapEmpty(t *testing.T) {
	out, _ := json.Marshal(New())
	if string(out) != "[]" {
		t.Fatalf("got %s", out)
	}
}
