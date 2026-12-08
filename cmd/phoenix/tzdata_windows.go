package main

// Windows has no IANA timezone database, so APP_TIMEZONE values such as
// Europe/Berlin would not load. Embed it in Windows builds.
import _ "time/tzdata"
