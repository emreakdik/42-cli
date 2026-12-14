// Package version holds build-time version metadata injected via ldflags.
package version

import "fmt"

var (
	// Version is the semantic version or git tag of the binary.
	Version = "dev"
	// Commit is the short git commit SHA.
	Commit = "none"
	// Date is the UTC build timestamp.
	Date = "unknown"
)

// String returns a human-readable build version summary.
func String() string {
	return fmt.Sprintf("%s (commit: %s, built: %s)", Version, Commit, Date)
}
