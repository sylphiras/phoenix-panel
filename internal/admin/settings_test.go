package admin

import (
	"encoding/json"
	"testing"
)

func TestSettingStringNumbers(t *testing.T) {
	for in, want := range map[any]string{json.Number("512"): "512", 3.5: "3.5", true: "true", nil: "", "x": "x"} {
		if got := settingString(in); got != want {
			t.Errorf("settingString(%v) = %q, want %q", in, got, want)
		}
	}
}
