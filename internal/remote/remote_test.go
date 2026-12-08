package remote

import (
	"testing"

	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
)

func TestMatchAndReplaceKeys(t *testing.T) {
	env := orderedmap.New()
	env.Set("SERVER_JARFILE", "server.jar")
	structure := map[string]any{
		"build": map[string]any{
			"default": map[string]any{"ip": "1.2.3.4", "port": int64(25565)},
			"env":     env,
			"memory":  int64(1024),
			"ports":   orderedmap.New(),
		},
	}
	cases := map[string]string{
		"{{server.build.default.port}}":         "25565",
		"0.0.0.0:{{server.build.default.port}}": "0.0.0.0:25565",
		"{{env.SERVER_JARFILE}}":                "server.jar",
		"{{env.MISSING}}":                       "",
		// Legacy modifiers are rewritten, then left for Wings (upstream quirk).
		"{{env.SERVER_PORT}}":                "{{server.build.default.port}}",
		"{{server.build.env.SERVER_MEMORY}}": "{{server.build.memory}}",
		"{{config.docker.interface}}":        "{{config.docker.network.interface}}",
		"{{other.key}}":                      "{{other.key}}",
	}
	for in, want := range cases {
		got, err := matchAndReplaceKeys(in, structure)
		if err != nil || got != want {
			t.Errorf("%q: got %v (%v), want %q", in, got, err, want)
		}
	}
	if _, err := matchAndReplaceKeys("{{server.build.default}}", structure); err == nil {
		t.Error("an array placeholder should fail like PHP's Array to string conversion")
	}
	if v, _ := matchAndReplaceKeys(true, structure); v != true {
		t.Error("non-strings are returned unchanged")
	}
}

func TestPHPJSONEncode(t *testing.T) {
	v, _ := orderedmap.Decode([]byte(`{"files":["/a/b.txt","ü","😀"],"n":1.0,"big":1e25,"small":0.00001,"i":10,"list":{"0":"a","1":"b"},"empty":{}}`))
	got, err := phpJSONEncode(v)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"files":["\/a\/b.txt","\u00fc","\ud83d\ude00"],"n":1,"big":1.0e+25,"small":1.0e-5,"i":10,"list":["a","b"],"empty":[]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestURLWindow(t *testing.T) {
	if got := urlWindow(1, 3); len(got) != 3 {
		t.Errorf("small: %v", got)
	}
	got := urlWindow(10, 20)
	want := []int64{1, 2, 0, 7, 8, 9, 10, 11, 12, 13, 0, 19, 20}
	if len(got) != len(want) {
		t.Fatalf("slider: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("slider: %v", got)
		}
	}
}
