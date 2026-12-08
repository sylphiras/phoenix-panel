package cron

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// testdata/php_next.json holds getNextRunDate() results from
// dragonmantank/cron-expression v3.6.0 for several start times.
func TestMatchesPHP(t *testing.T) {
	b, err := os.ReadFile("testdata/php_next.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][3]string
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		now, _ := time.ParseInLocation("2006-01-02 15:04:05", c[0], time.UTC)
		e, err := Parse(c[1])
		got := "ERR"
		if err == nil {
			if next, err := e.Next(now); err == nil {
				got = next.Format("2006-01-02 15:04")
			}
		}
		if got != c[2] {
			t.Errorf("%q from %s: got %s, want %s", c[1], c[0], got, c[2])
		}
	}
}
