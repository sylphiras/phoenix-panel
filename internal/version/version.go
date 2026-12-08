// Package version holds build information, set at link time with -ldflags.
package version

// Version is the Phoenix release, e.g. "v0.1.0". Overridden at build time.
var Version = "dev"

// Commit is the git commit the binary was built from. Overridden at build time.
var Commit = "unknown"
