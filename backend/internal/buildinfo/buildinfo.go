// Package buildinfo holds what is stamped in at build time.
package buildinfo

// Both are set with -ldflags "-X myvm/internal/buildinfo.Version=...".
var (
	Version = "dev"
	Images  = "local" // where the images of this build are, such as ghcr.io/<owner>
)
