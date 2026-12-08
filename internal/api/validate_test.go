package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestValidatorMessages(t *testing.T) {
	v := &Validator{Attributes: map[string]string{"external_id": "Third Party Identifier"}}
	in := Input{
		"email":       "not-an-email",
		"name":        "bad name!",
		"memory":      json.Number("0"),
		"external_id": json.Number("5"),
		"public":      "yes",
	}
	err := v.Validate(context.Background(), in, Rules{
		{Field: "email", Rules: "required|email|between:1,191"},
		{Field: "username", Rules: "required|between:1,191"},
		{Field: "name", Rules: `required|regex:/^([\w .-]{1,100})$/`},
		{Field: "memory", Rules: "required|numeric|min:1"},
		{Field: "external_id", Rules: "sometimes|nullable|string|max:191"},
		{Field: "public", Rules: "boolean"},
		{Field: "description", Rules: "string|nullable"},
	})
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("expected validation error, got %v", err)
	}
	want := []struct{ field, rule, detail string }{
		{"email", "email", "The email must be a valid email address."},
		{"username", "required", "The username field is required."},
		{"name", "regex", "The name format is invalid."},
		{"memory", "min", "The memory must be at least 1."},
		{"external_id", "string", "The Third Party Identifier must be a string."},
		{"public", "boolean", "The public field must be true or false."},
	}
	got := e.Objects()
	if len(got) != len(want) {
		t.Fatalf("got %d errors: %+v", len(got), got)
	}
	for i, w := range want {
		g := got[i]
		m, _ := g.Meta.(ValidationMeta)
		if m.SourceField != w.field || m.Rule != w.rule || g.Detail != w.detail || g.Status != "422" || g.Code != "ValidationException" {
			t.Errorf("error %d = %+v, want %+v", i, g, w)
		}
	}
}

func TestSplitRulesWithRegexPipe(t *testing.T) {
	got := splitRules(`required|regex:/^(a|b)$/i|max:5`)
	if len(got) != 3 || got[1] != `regex:/^(a|b)$/i` {
		t.Errorf("got %q", got)
	}
}

func TestIncludes(t *testing.T) {
	inc := ParseIncludes("servers.node.location, location,,")
	if !inc.Has("servers") || !inc.Sub("servers").Has("node") || inc.Sub("servers").Sub("node").Has("location") || !inc.Has("location") {
		t.Errorf("includes = %#v", inc)
	}
}

func TestItemJSON(t *testing.T) {
	it := NewItem("user", map[string]any{"id": 1})
	it.With("servers", List{})
	it.With("node", Null{})
	b, err := json.Marshal(it)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"object":"user","attributes":{"id":1,"relationships":{"servers":{"object":"list","data":[]},"node":{"object":"null_resource","attributes":null}}}}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}
