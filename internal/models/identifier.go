package models

import (
	"encoding/base32"
	"strings"

	"github.com/google/uuid"
)

var identifierEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// Identifier builds the "realtime identifier" of HasRealtimeIdentifier:
// prefix + "_" + unpadded lowercase base32 of the UUID's bytes.
func Identifier(prefix, id string) string {
	u, err := uuid.Parse(id)
	if err != nil {
		return prefix + "_"
	}
	return prefix + "_" + strings.ToLower(identifierEncoding.EncodeToString(u[:]))
}

// Name is the user's full name (User::getNameAttribute).
func (u *User) Name() string {
	first, last := "", ""
	if u.NameFirst != nil {
		first = *u.NameFirst
	}
	if u.NameLast != nil {
		last = *u.NameLast
	}
	return first + " " + last
}
