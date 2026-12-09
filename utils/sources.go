package utils

import (
	"strings"

	"github.com/PlakarKorp/kloset/snapshot/header"
)

func SourcesSummary(sources []header.Source) (size uint64, directories string) {
	sourceDirs := make([]string, 0, len(sources))
	for _, source := range sources {
		size += source.Summary.Directory.Size + source.Summary.Below.Size
		sourceDirs = append(sourceDirs, source.Importer.Directory)
	}
	return size, strings.Join(sourceDirs, " ")
}
