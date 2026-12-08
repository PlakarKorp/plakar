package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/PlakarKorp/integration-sdk/location"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/kloset/snapshot/header"
	"github.com/PlakarKorp/kloset/snapshot/vfs"
	"github.com/PlakarKorp/plakar/cached"
)

type RepositoryInfoSnapshots struct {
	Total           int        `json:"total"`
	StorageSize     int64      `json:"storage_size"`
	LogicalSize     int64      `json:"logical_size"`
	Efficiency      float64    `json:"efficiency"`
	SnapshotsPerDay []int      `json:"snapshots_per_day"`
	LastSnapshot    *time.Time `json:"last_snapshot"`
}

type RepositoryInfoResponse struct {
	Location      string                  `json:"location"`
	Snapshots     RepositoryInfoSnapshots `json:"snapshots"`
	Configuration storage.Configuration   `json:"configuration"`
	OS            string                  `json:"os"`
	Arch          string                  `json:"arch"`
	Browsable     bool                    `json:"browsable"`
}

func getNSnapshotsPerDay(repo *repository.Repository, ndays int) ([]int, *time.Time, error) {
	nSnapshotsPerDay := make([]int, ndays)
	var lastSnapshot *time.Time
	for snapshotID, err := range repo.ListSnapshots() {
		if err != nil {
			// XXX - temporarily ignore errors in List snapshots iteration, it is safe here
			continue
		}
		snap, err := snapshot.Load(repo, snapshotID)
		if err != nil {
			continue
		}
		if lastSnapshot == nil || snap.Header.Timestamp.After(*lastSnapshot) {
			timestamp := snap.Header.Timestamp
			lastSnapshot = &timestamp
		}
		if !snap.Header.Timestamp.Before(repo.Configuration().Timestamp.AddDate(0, 0, -ndays)) {
			dayIndex := time.Since(snap.Header.Timestamp).Hours() / 24
			if dayIndex < float64(ndays) {
				nSnapshotsPerDay[(ndays-1)-int(dayIndex)]++
			}
		}
		snap.Close()
	}

	return nSnapshotsPerDay, lastSnapshot, nil
}

func (ui *uiserver) repositoryInfo(w http.ResponseWriter, r *http.Request) error {
	nSnapshots, logicalSize, err := snapshot.LogicalSize(ui.repository)
	if err != nil {
		return fmt.Errorf("unable to calculate logical size: %w", err)
	}

	nSnapshotsPerDay, lastSnapshot, err := getNSnapshotsPerDay(ui.repository, 30)
	if err != nil {
		return fmt.Errorf("unable to calculate snapshots per day: %w", err)
	}

	efficiency := float64(0)
	storageSize, err := ui.repository.StorageSize()
	if err != nil {
		return fmt.Errorf("unable to compute storage size: %w", err)
	}

	if storageSize == -1 || logicalSize == 0 {
		efficiency = -1
	} else {
		usagePercent := (float64(storageSize) / float64(logicalSize)) * 100
		if usagePercent <= 100 {
			savings := 100 - usagePercent
			efficiency = savings
		} else {
			increase := usagePercent - 100
			if increase > 100 {
				efficiency = -1
			} else {
				efficiency = -1 * increase
			}
		}
	}

	var (
		loc   = ui.repository.Type() + "://"
		flags = ui.repository.Store().Flags()
	)

	if host := ui.repository.Origin(); host != "" && (flags&location.FLAG_LOCALFS) == 0 {
		loc += host
	}
	if root := ui.repository.Root(); root != "" && root != "/" {
		loc += root
	}

	return json.NewEncoder(w).Encode(Item[RepositoryInfoResponse]{Item: RepositoryInfoResponse{
		Location: loc,
		Snapshots: RepositoryInfoSnapshots{
			Total:           nSnapshots,
			StorageSize:     storageSize,
			LogicalSize:     logicalSize,
			Efficiency:      efficiency,
			SnapshotsPerDay: nSnapshotsPerDay,
			LastSnapshot:    lastSnapshot,
		},
		Configuration: ui.config,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		Browsable:     true,
	}})
}

func (ui *uiserver) repositorySnapshots(w http.ResponseWriter, r *http.Request) error {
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

	importerType, _, err := QueryParamToString(r, "importer")
	if err != nil {
		return err
	}

	since, err := QueryParamToTime(r, "since")
	if err != nil {
		return err
	}
	before, err := QueryParamToTime(r, "before")
	if err != nil {
		return err
	}

	tags := QueryParamToStrings(r, "tag")
	path, _, err := QueryParamToString(r, "path")
	if err != nil {
		return err
	}

	sortKeys, err := QueryParamToSortKeys(r, "sort", "Timestamp")
	if err != nil {
		return err
	}

	indexed, unreadable, err := ui.indexedSnapshots()
	if err != nil {
		return err
	}
	if len(unreadable) > 0 {
		// The same one at every request: an error starts with its snapshot.
		return slices.MinFunc(unreadable, func(a, b error) int {
			return strings.Compare(a.Error(), b.Error())
		})
	}

	source := sourceFilter(query)
	totalSnapshots := int(0)
	headers := make([]header.Header, 0)
	for _, h := range indexed {
		if importerType != "" && (len(h.Sources) == 0 || !strings.EqualFold(h.Sources[0].Importer.Type, importerType)) {
			continue
		}

		if !matchesFilters(h, since, before, tags, path) {
			continue
		}

		if !hasSource(h, source) {
			continue
		}

		headers = append(headers, *h)
		totalSnapshots++
	}

	if limit == 0 {
		limit = uint32(len(headers))
	}

	// The index hands the headers in no order. The identifier settles equal
	// keys, and is the whole order under a key SortHeaders does not compare.
	slices.SortFunc(headers, func(a, b header.Header) int {
		return bytes.Compare(a.Identifier[:], b.Identifier[:])
	})
	header.SortHeaders(headers, append(sortKeys, "Identifier"))
	if offset > uint32(len(headers)) {
		headers = []header.Header{}
	} else if offset+limit > uint32(len(headers)) {
		headers = headers[offset:]
	} else {
		headers = headers[offset : offset+limit]
	}

	items := Items[header.Header]{
		Total: totalSnapshots,
		Items: make([]header.Header, len(headers)),
	}
	copy(items.Items, headers)

	return json.NewEncoder(w).Encode(items)
}

func matchesFilters(h *header.Header, since, before time.Time, tags []string, path string) bool {
	if !since.IsZero() && h.Timestamp.Before(since) {
		return false
	}
	if !before.IsZero() && h.Timestamp.After(before) {
		return false
	}
	for _, tag := range tags {
		if !h.HasTag(tag) {
			return false
		}
	}
	// A part of a source directory matches, so that "www" finds /var/www.
	return path == "" || slices.ContainsFunc(h.Sources, func(source header.Source) bool {
		return strings.Contains(source.Importer.Directory, path)
	})
}

// hasSource tells whether one source of the snapshot passes the filter. A
// snapshot without any source is matched as a source whose type, origin and
// root are empty, as summarizeSources does.
func hasSource(h *header.Header, matches func(header.Importer) bool) bool {
	if len(h.Sources) == 0 {
		return matches(header.Importer{})
	}
	return slices.ContainsFunc(h.Sources, func(source header.Source) bool {
		return matches(source.Importer)
	})
}

func (ui *uiserver) repositoryFacets(w http.ResponseWriter, r *http.Request) error {
	if !ui.norefresh {
		if _, err := cached.RebuildStateFromStore(ui.ctx, ui.repository.Configuration().RepositoryID, ui.ctx.StoreConfig, false); err != nil {
			return err
		}
	}

	tags, paths := []string{}, []string{}
	for snapshotID, err := range ui.repository.ListSnapshots() {
		if err != nil {
			// XXX - temporarily ignore errors in List snapshots iteration, it is safe here
			continue
		}
		snap, err := snapshot.Load(ui.repository, snapshotID)
		if err != nil {
			// An unreadable snapshot must not hide the values of the others.
			continue
		}
		for _, tag := range snap.Header.Tags {
			if strings.TrimSpace(tag) != "" {
				tags = append(tags, tag)
			}
		}
		for _, source := range snap.Header.Sources {
			paths = append(paths, source.Importer.Directory)
		}
		snap.Close()
	}
	slices.Sort(tags)
	slices.Sort(paths)

	return json.NewEncoder(w).Encode(struct {
		Tags  []string `json:"tags"`
		Paths []string `json:"paths"`
	}{
		Tags:  slices.Compact(tags),
		Paths: slices.Compact(paths),
	})
}

func (ui *uiserver) repositoryImporterTypes(w http.ResponseWriter, r *http.Request) error {
	if !ui.norefresh {
		if _, err := cached.RebuildStateFromStore(ui.ctx, ui.repository.Configuration().RepositoryID, ui.ctx.StoreConfig, false); err != nil {
			return err
		}
	}

	importerTypesMap := make(map[string]struct{})
	for snapshotID, err := range ui.repository.ListSnapshots() {
		if err != nil {
			// XXX - temporarily ignore errors in List snapshots iteration, it is safe here
			continue
		}
		snap, err := snapshot.Load(ui.repository, snapshotID)
		if err != nil {
			return err
		}
		importerTypesMap[strings.ToLower(snap.Header.GetSource(0).Importer.Type)] = struct{}{}
	}

	importerTypes := make([]string, 0, len(importerTypesMap))
	for importerType := range importerTypesMap {
		importerTypes = append(importerTypes, importerType)
	}
	sort.Slice(importerTypes, func(i, j int) bool {
		return importerTypes[i] < importerTypes[j]
	})

	type Entry struct {
		Name string `json:"name"`
	}

	items := Items[Entry]{
		Total: len(importerTypes),
		Items: make([]Entry, len(importerTypes)),
	}
	for i, importerType := range importerTypes {
		items.Items[i] = Entry{Name: importerType}
	}

	return json.NewEncoder(w).Encode(items)
}

type TimelineLocation struct {
	Snapshot header.Header `json:"snapshot"`
	Entry    vfs.Entry     `json:"vfs_entry"`
}

func (ui *uiserver) repositoryLocatePathname(w http.ResponseWriter, r *http.Request) error {
	offset, err := QueryParamToUint32(r, "offset", 0, 0)
	if err != nil {
		return err
	}
	limit, err := QueryParamToUint32(r, "limit", 1, 50)
	if err != nil {
		return err
	}

	importerType, _, err := QueryParamToString(r, "importerType")
	if err != nil {
		return err
	}

	importerOrigin, _, err := QueryParamToString(r, "importerOrigin")
	if err != nil {
		return err
	}

	importerDirectory, _, err := QueryParamToString(r, "importerDirectory")
	if err != nil {
		return err
	}

	resource, _, err := QueryParamToString(r, "resource")
	if err != nil {
		return err
	}

	sortKeys, err := QueryParamToSortKeys(r, "sort", "Timestamp")
	if err != nil {
		return err
	}

	if !ui.norefresh {
		if _, err := cached.RebuildStateFromStore(ui.ctx, ui.repository.Configuration().RepositoryID, ui.ctx.StoreConfig, false); err != nil {
			return err
		}
	}

	totalSnapshots := int(0)
	locations := make([]TimelineLocation, 0)
	for snapshotID, err := range ui.repository.ListSnapshots() {
		if err != nil {
			// XXX - temporarily ignore errors in List snapshots iteration, it is safe here
			continue
		}
		snap, err := snapshot.Load(ui.repository, snapshotID)
		if err != nil {
			return err
		}

		if importerType != "" && !strings.EqualFold(snap.Header.GetSource(0).Importer.Type, importerType) {
			snap.Close()
			continue
		}

		if importerOrigin != "" && !strings.EqualFold(snap.Header.GetSource(0).Importer.Origin, importerOrigin) {
			snap.Close()
			continue
		}

		if importerDirectory != "" && !strings.EqualFold(snap.Header.GetSource(0).Importer.Directory, importerDirectory) {
			snap.Close()
			continue
		}

		pvfs, err := snap.Filesystem()
		if err != nil {
			snap.Close()
			continue
		}

		entry, err := pvfs.GetEntry(resource)
		if err != nil {
			snap.Close()
			continue
		}

		locations = append(locations, TimelineLocation{
			Snapshot: *snap.Header,
			Entry:    *entry,
		})
		totalSnapshots++
		snap.Close()
	}

	if limit == 0 {
		limit = uint32(len(locations))
	}

	sortFunc := func(a, b TimelineLocation) int {
		if a.Snapshot.Timestamp.Before(b.Snapshot.Timestamp) {
			return -1
		}
		if a.Snapshot.Timestamp.After(b.Snapshot.Timestamp) {
			return 1
		}
		return 0
	}

	if len(sortKeys) > 0 {
		switch sortKeys[0] {
		case "-Timestamp":
			sortFunc = func(a, b TimelineLocation) int {
				if a.Snapshot.Timestamp.After(b.Snapshot.Timestamp) {
					return -1
				}
				if a.Snapshot.Timestamp.Before(b.Snapshot.Timestamp) {
					return 1
				}
				return 0
			}
		}
	}

	slices.SortFunc(locations, sortFunc)

	if offset > uint32(len(locations)) {
		locations = []TimelineLocation{}
	} else if offset+limit > uint32(len(locations)) {
		locations = locations[offset:]
	} else {
		locations = locations[offset : offset+limit]
	}

	items := Items[TimelineLocation]{
		Total: totalSnapshots,
		Items: make([]TimelineLocation, 0, len(locations)),
	}
	items.Items = append(items.Items, locations...)

	return json.NewEncoder(w).Encode(items)
}
