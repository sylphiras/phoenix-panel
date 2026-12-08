package models

import "testing"

func TestIdentifierMatchesPterodactyl(t *testing.T) {
	// Taken from a real Pterodactyl 1.15 login response.
	got := Identifier("user", "bf0ca3ab-6dd8-438c-a539-56a00d07d87d")
	if got != "user_x4gkhk3n3bbyzjjzk2qa2b6ypu" {
		t.Fatalf("got %s", got)
	}
}
