/*
 * Copyright (c) 2026 Gilles Chehade <gilles@poolp.org>
 *
 * Permission to use, copy, modify, and distribute this software for any
 * purpose with or without fee is hereby granted, provided that the above
 * copyright notice and this permission notice appear in all copies.
 *
 * THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
 * WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
 * MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
 * ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
 * WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
 * ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
 * OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
 */

package api

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/snapshot/header"
)

// RepositorySource sums up the snapshots of one source: a distinct type,
// origin and root found in the snapshot headers.
type RepositorySource struct {
	Type   string `json:"type"`
	Origin string `json:"origin"`
	Root   string `json:"root"`
	// NoSource marks the entry of the snapshots that record no source.
	NoSource bool `json:"no_source"`

	Snapshots int `json:"snapshots"`
	// TotalSize adds up the size of the source in every snapshot, once per
	// time a snapshot records it; Snapshots counts each snapshot once.
	TotalSize uint64                 `json:"total_size"`
	First     time.Time              `json:"first"`
	Latest    RepositorySourceLatest `json:"latest"`
}

// RepositorySourceLatest is the most recent snapshot of a source, with the
// figures of that source in it. SourceIndex is -1 when it records no source.
type RepositorySourceLatest struct {
	Snapshot    objects.MAC `json:"snapshot"`
	Timestamp   time.Time   `json:"timestamp"`
	SourceIndex int         `json:"source_index"`
	Size        uint64      `json:"size"`
	Files       uint64      `json:"files"`
	Errors      uint64      `json:"errors"`
}

// RepositorySources is a page of sources. Total counts the sources of the
// whole result, Snapshots the snapshots they come from, each once however
// many sources it has, and Unreadable the snapshots left out because their
// header could not be read.
type RepositorySources struct {
	Total      int                `json:"total"`
	Snapshots  int                `json:"snapshots"`
	Unreadable int                `json:"unreadable"`
	Items      []RepositorySource `json:"items"`
}

// sourceFilter selects sources on the type, origin and root parameters of a
// request. A parameter that is given must match, even empty: the type
// whatever its case, origin and root exactly.
func sourceFilter(query url.Values) func(header.Importer) bool {
	return func(importer header.Importer) bool {
		return (!query.Has("type") || strings.EqualFold(importer.Type, query.Get("type"))) &&
			(!query.Has("origin") || importer.Origin == query.Get("origin")) &&
			(!query.Has("root") || importer.Directory == query.Get("root"))
	}
}

type sourceKey struct {
	importer header.Importer
	noSource bool
}

type sourceSummary struct {
	RepositorySource
	counted *header.Header // last snapshot counted: a header's sources are added back to back
}

type sourceSummaries map[sourceKey]*sourceSummary

// add counts one source of the snapshot h, with its figures in it.
func (s sourceSummaries) add(key sourceKey, h *header.Header, latest RepositorySourceLatest) {
	summary := s[key]
	if summary == nil {
		summary = &sourceSummary{RepositorySource: RepositorySource{
			Type:     key.importer.Type,
			Origin:   key.importer.Origin,
			Root:     key.importer.Directory,
			NoSource: key.noSource,
			First:    h.Timestamp,
			Latest:   latest,
		}}
		s[key] = summary
	}
	summary.TotalSize += latest.Size
	// The same source twice in one snapshot is one snapshot.
	if summary.counted == h {
		return
	}
	summary.counted = h

	summary.Snapshots++
	if h.Timestamp.Before(summary.First) {
		summary.First = h.Timestamp
	}
	// The identifier settles equal timestamps, for a stable answer.
	if order := h.Timestamp.Compare(summary.Latest.Timestamp); order > 0 ||
		order == 0 && bytes.Compare(h.Identifier[:], summary.Latest.Snapshot[:]) > 0 {
		summary.Latest = latest
	}
}

// summarizeSources groups the sources of the given snapshots that the filter
// matches, and counts the snapshots that have one. A snapshot without any
// source falls under an entry of its own, matched as a source whose type,
// origin and root are empty.
func summarizeSources(headers []*header.Header, matches func(header.Importer) bool) ([]RepositorySource, int) {
	var (
		summaries = make(sourceSummaries)
		snapshots = 0
	)
	for _, h := range headers {
		matched := false
		if len(h.Sources) == 0 && matches(header.Importer{}) {
			matched = true
			summaries.add(sourceKey{noSource: true}, h, RepositorySourceLatest{
				Snapshot:    h.Identifier,
				Timestamp:   h.Timestamp,
				SourceIndex: -1,
			})
		}
		for i, source := range h.Sources {
			if !matches(source.Importer) {
				continue
			}
			matched = true
			summaries.add(sourceKey{importer: source.Importer}, h, RepositorySourceLatest{
				Snapshot:    h.Identifier,
				Timestamp:   h.Timestamp,
				SourceIndex: i,
				Size:        source.Summary.Directory.Size + source.Summary.Below.Size,
				Files:       source.Summary.Directory.Files + source.Summary.Below.Files,
				Errors:      source.Summary.Directory.Errors + source.Summary.Below.Errors,
			})
		}
		if matched {
			snapshots++
		}
	}

	sources := make([]RepositorySource, 0, len(summaries))
	for _, summary := range summaries {
		sources = append(sources, summary.RepositorySource)
	}
	return sources, snapshots
}

var sourceSortKeys = map[string]func(a, b RepositorySource) int{
	"Type":      func(a, b RepositorySource) int { return strings.Compare(a.Type, b.Type) },
	"Origin":    func(a, b RepositorySource) int { return strings.Compare(a.Origin, b.Origin) },
	"Root":      func(a, b RepositorySource) int { return strings.Compare(a.Root, b.Root) },
	"Snapshots": func(a, b RepositorySource) int { return cmp.Compare(a.Snapshots, b.Snapshots) },
	"TotalSize": func(a, b RepositorySource) int { return cmp.Compare(a.TotalSize, b.TotalSize) },
	"First":     func(a, b RepositorySource) int { return a.First.Compare(b.First) },
	"Latest":    func(a, b RepositorySource) int { return a.Latest.Timestamp.Compare(b.Latest.Timestamp) },
	"Size":      func(a, b RepositorySource) int { return cmp.Compare(a.Latest.Size, b.Latest.Size) },
}

// noSourceFirst puts the entry without a source before a source whose type,
// origin and root are empty.
func noSourceFirst(a, b RepositorySource) int {
	switch {
	case a.NoSource == b.NoSource:
		return 0
	case a.NoSource:
		return -1
	default:
		return 1
	}
}

// sourceOrder parses a comma-separated list of source sort keys, each given
// once and descending when prefixed with "-". Sources that the keys leave
// equal, all of them without a key, are ordered by type, origin and root.
func sourceOrder(query url.Values, param string) (func(a, b RepositorySource) int, error) {
	order := []func(a, b RepositorySource) int{}
	seen := make(map[string]bool)
	for _, key := range strings.Split(query.Get(param), ",") {
		if key = strings.TrimSpace(key); key == "" {
			continue
		}
		name, descending := strings.CutPrefix(key, "-")
		compare, ok := sourceSortKeys[name]
		if !ok {
			return nil, parameterError(param, InvalidArgument, fmt.Errorf("%w: %s", ErrInvalidSortKey, key))
		}
		if seen[name] {
			return nil, parameterError(param, InvalidArgument, fmt.Errorf("%w: %s", ErrDuplicateSortKey, key))
		}
		seen[name] = true
		if descending {
			ascending := compare
			compare = func(a, b RepositorySource) int { return ascending(b, a) }
		}
		order = append(order, compare)
	}
	order = append(order, sourceSortKeys["Type"], sourceSortKeys["Origin"], sourceSortKeys["Root"], noSourceFirst)

	return func(a, b RepositorySource) int {
		for _, compare := range order {
			if c := compare(a, b); c != 0 {
				return c
			}
		}
		return 0
	}, nil
}

// repositorySources serves GET /api/repository/sources: the sources of the
// snapshots, filtered, sorted and paged. Snapshots that record no source
// share one entry with no_source set, and unreadable counts every snapshot
// whose header could not be read, whatever the filter.
func (ui *uiserver) repositorySources(w http.ResponseWriter, r *http.Request) error {
	query, err := requestQuery(r)
	if err != nil {
		return err
	}

	offset, err := QueryParamToUint32(r, "offset", 0, 0)
	if err != nil {
		return err
	}
	limit, err := QueryParamToUint32(r, "limit", 1, 50)
	if err != nil {
		return err
	}

	order, err := sourceOrder(query, "sort")
	if err != nil {
		return err
	}

	headers, unreadable, err := ui.indexedSnapshots()
	if err != nil {
		return err
	}

	sources, snapshots := summarizeSources(headers, sourceFilter(query))
	slices.SortFunc(sources, order)

	page := sources[min(int(offset), len(sources)):]
	page = page[:min(int(limit), len(page))]

	return json.NewEncoder(w).Encode(RepositorySources{
		Total:      len(sources),
		Snapshots:  snapshots,
		Unreadable: len(unreadable),
		Items:      page,
	})
}
