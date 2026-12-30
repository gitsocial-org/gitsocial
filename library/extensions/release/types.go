// types.go - Release extension data types
package release

import (
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/result"
)

type Result[T any] = result.Result[T]

type Release struct {
	resolve.ItemHead
	Subject          string
	Body             string
	Version          string
	Tag              string
	Prerelease       bool
	Artifacts        []string
	ArtifactURL      string
	Checksums        string
	SignedBy         string
	SBOM             string
	HasProposedEdits bool
	IsUnpushed       bool
	Comments         int
}

type ArtifactResult struct {
	Version string
	Files   []ArtifactInfo
}

type ArtifactInfo struct {
	Filename string
	Size     int64
	SHA256   string
}
