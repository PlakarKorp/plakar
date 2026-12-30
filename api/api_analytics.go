package api

import (
	"cmp"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/kloset/snapshot/header"
	"github.com/PlakarKorp/kloset/snapshot/vfs"
	"github.com/PlakarKorp/plakar/cached"
	"github.com/PlakarKorp/plakar/reporting"
)

const (
	analyticsDefaultDays = 91
	analyticsMaxDays     = 3650

	// Up to this many days an interval is a day, beyond it is a week.
	analyticsMaxDailyDays = 31

	// Sources that get a series of their own; the others are added up.
	analyticsMaxSeries = 5

	// A source needs that many gaps between backups to have a rhythm, which
	// only depends on the latest ones: pruning thins out the oldest.
	analyticsMinRhythmGaps = 3
	analyticsRhythmGaps    = 10

	analyticsMinSuddenChange = 1 << 20
)

type AnalyticsFileTypes struct {
	Audio       uint64 `json:"audio"`
	Video       uint64 `json:"video"`
	Image       uint64 `json:"image"`
	Text        uint64 `json:"text"`
	Application uint64 `json:"application"`
	Other       uint64 `json:"other"`
}

type AnalyticsInterval struct {
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	Snapshots  int       `json:"snapshots"`
	WithErrors int       `json:"with_errors"`

	// Nil when no snapshot was taken in the interval.
	MedianDuration *time.Duration `json:"median_duration"`

	// Size at the end of the interval of each of the first analyticsMaxSeries
	// sources, in the order of Sources; OtherSize adds up the rest.
	Sizes     []uint64 `json:"sizes"`
	OtherSize uint64   `json:"other_size"`

	// Bytes that backups added to the store, nil when reports do not go back
	// that far.
	Written *int64 `json:"written"`
}

type AnalyticsSource struct {
	Importer     header.Importer `json:"importer"`
	Size         uint64          `json:"size"`
	Snapshots    int             `json:"snapshots"`
	LastSnapshot time.Time       `json:"last_snapshot"`

	Files uint64 `json:"files"`

	// Nil when no kept snapshot predates the period.
	SizeChange  *int64 `json:"size_change"`
	FilesChange *int64 `json:"files_change"`

	// Size in the snapshot before the last, nil unless it changed suddenly.
	SuddenFrom *uint64 `json:"sudden_from"`

	// Days there usually are between two backups, nil when there is no telling.
	UsualDays *int `json:"usual_days"`
	Overdue   bool `json:"overdue"`

	// Bytes that backups added to the store in the period, nil when no report
	// tells.
	Written *int64 `json:"written"`
}

type AnalyticsCheck struct {
	Timestamp time.Time `json:"timestamp"`
	Snapshots int       `json:"snapshots"`
	Errors    uint64    `json:"errors"`
}

// AnalyticsActivity is what the reports of this machine tell about the store.
type AnalyticsActivity struct {
	Written     int64           `json:"written"`
	LastCheck   *AnalyticsCheck `json:"last_check"`
	LastRestore *time.Time      `json:"last_restore"`
}

type AnalyticsResponse struct {
	IntervalDays int `json:"interval_days"`

	// Snapshots that could not be loaded, and are missing from the figures.
	Unreadable int `json:"unreadable"`

	Size           uint64         `json:"size"`
	SizeChange     *int64         `json:"size_change"`
	Snapshots      int            `json:"snapshots"`
	WithErrors     int            `json:"with_errors"`
	MedianDuration *time.Duration `json:"median_duration"`

	FileTypes AnalyticsFileTypes  `json:"file_types"`
	Intervals []AnalyticsInterval `json:"intervals"`

	// Nil when the reports could not be read.
	Activity *AnalyticsActivity `json:"activity"`

	// Every source of the store, the largest first.
	Sources []AnalyticsSource `json:"sources"`
}

func (ui *uiserver) repositoryAnalytics(w http.ResponseWriter, r *http.Request) error {
	days, err := QueryParamToUint32(r, "days", 1, analyticsDefaultDays)
	if err != nil {
		return err
	}
	if days > analyticsMaxDays {
		return parameterError("days", BadNumber, ErrNumberOutOfRange)
	}

	if !ui.norefresh {
		if _, err := cached.RebuildStateFromStore(ui.ctx, ui.repository.CacheID(), ui.ctx.StoreConfig, false); err != nil {
			return err
		}
	}

	unreadable := 0
	var headers []*header.Header
	for snapshotID, err := range ui.repository.ListSnapshots() {
		if err != nil {
			unreadable++
			continue
		}
		snap, err := snapshot.Load(ui.repository, snapshotID)
		if err != nil {
			unreadable++
			continue
		}
		headers = append(headers, snap.Header)
		snap.Close()
	}

	res := computeAnalytics(headers, time.Now(), int(days))
	res.Unreadable = unreadable
	if err := ui.addActivity(&res); err != nil {
		ui.ctx.GetLogger().Warn("analytics: %s", err)
	}
	return json.NewEncoder(w).Encode(Item[AnalyticsResponse]{Item: res})
}

// addActivity completes the figures with those that only reports have.
func (ui *uiserver) addActivity(res *AnalyticsResponse) error {
	db, err := reporting.OpenReportDB(ui.ctx.CacheDir)
	if err != nil {
		return err
	}
	defer db.Close()

	storeID := ui.repository.CacheID()
	var activity AnalyticsActivity

	for report, err := range db.Reports(storeID, "check") {
		if err != nil {
			return err
		}
		// A check that matched no snapshot checked nothing.
		if check := report.Check; check != nil && len(check.Checks) > 0 {
			activity.LastCheck = &AnalyticsCheck{
				Timestamp: report.Timestamp,
				Snapshots: len(check.Checks),
				Errors:    check.Errors,
			}
			break
		}
	}

	for report, err := range db.Reports(storeID, "restore") {
		if err != nil {
			return err
		}
		activity.LastRestore = &report.Timestamp
		break
	}

	first, err := db.FirstReport(storeID)
	if err != nil {
		return err
	}

	written := make([]int64, len(res.Intervals))
	type origin struct{ origin, root string }
	writtenBySource := make(map[origin]int64)
	for report, err := range db.Reports(storeID, "backup") {
		if err != nil {
			return err
		}
		if report.Timestamp.Before(res.Intervals[0].Start) {
			break
		}
		if report.Backup == nil {
			continue
		}
		n := report.Backup.Store.BytesWritten
		activity.Written += n
		written[res.intervalAt(report.Timestamp)] += n
		writtenBySource[origin{report.Backup.Origin, report.Backup.Root}] += n
	}

	for i := range res.Intervals {
		if !first.IsZero() && first.Before(res.Intervals[i].End) {
			res.Intervals[i].Written = &written[i]
		}
	}
	for i := range res.Sources {
		source := &res.Sources[i]
		if n, ok := writtenBySource[origin{source.Importer.Origin, source.Importer.Directory}]; ok {
			source.Written = &n
		}
	}
	res.Activity = &activity
	return nil
}

// intervalAt returns the index of the interval of a time in the period. The
// clock of another machine may be ahead of ours: the last one has no end.
func (res *AnalyticsResponse) intervalAt(t time.Time) int {
	index := len(res.Intervals) - 1
	for index > 0 && t.Before(res.Intervals[index].Start) {
		index--
	}
	return index
}

type sizeAt struct {
	timestamp time.Time
	size      uint64
	files     uint64
}

type sourceHistory struct {
	AnalyticsSource
	latest vfs.Summary
	sizes  []sizeAt // oldest first
}

// on returns the size as of the last snapshot taken by t, if there is one.
func (s *sourceHistory) on(t time.Time) (sizeAt, bool) {
	i := sort.Search(len(s.sizes), func(i int) bool { return s.sizes[i].timestamp.After(t) })
	if i == 0 {
		return sizeAt{}, false
	}
	return s.sizes[i-1], true
}

// setSudden tells a size that at least doubled or halved since the snapshot
// before, small sources aside.
func (s *sourceHistory) setSudden() {
	if len(s.sizes) < 2 {
		return
	}
	previous := s.sizes[len(s.sizes)-2].size
	small, large := min(previous, s.Size), max(previous, s.Size)
	if large-small >= analyticsMinSuddenChange && large/2 >= small {
		s.SuddenFrom = &previous
	}
}

// setRhythm tells how often the source is backed up, in days so that several
// backups in a row count as one, and whether the next one is overdue.
func (s *sourceHistory) setRhythm(now time.Time) {
	var gaps []int
	var last time.Time
	for i := len(s.sizes) - 1; i >= 0 && len(gaps) < analyticsRhythmGaps; i-- {
		y, m, d := s.sizes[i].timestamp.In(now.Location()).Date()
		date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		if !last.IsZero() && date.Before(last) {
			gaps = append(gaps, int(last.Sub(date).Hours()/24))
		}
		last = date
	}
	if len(gaps) < analyticsMinRhythmGaps {
		return
	}

	slices.Sort(gaps)
	usual := gaps[len(gaps)/2]
	s.UsualDays = &usual

	// The longest gap lets weekends pass.
	limit := max(2*usual, gaps[len(gaps)-1]+1)
	s.Overdue = now.After(s.LastSnapshot.AddDate(0, 0, limit))
}

// computeAnalytics sums up snapshots over the intervals that end at now and
// cover at least the given number of days.
func computeAnalytics(headers []*header.Header, now time.Time, days int) AnalyticsResponse {
	intervalDays := 1
	if days > analyticsMaxDailyDays {
		intervalDays = 7
	}
	count := (days + intervalDays - 1) / intervalDays

	res := AnalyticsResponse{
		IntervalDays: intervalDays,
		Intervals:    make([]AnalyticsInterval, count),
		Sources:      make([]AnalyticsSource, 0),
	}
	for i := range res.Intervals {
		// Calendar days, not 24 hours: the clock may have changed in between.
		res.Intervals[i].Start = now.AddDate(0, 0, (i-count)*intervalDays)
		res.Intervals[i].End = now.AddDate(0, 0, (i+1-count)*intervalDays)
	}
	start := res.Intervals[0].Start

	slices.SortStableFunc(headers, func(a, b *header.Header) int {
		return a.Timestamp.Compare(b.Timestamp)
	})

	histories := make(map[header.Importer]*sourceHistory)
	var durations []time.Duration
	durationsPerInterval := make([][]time.Duration, count)

	for _, h := range headers {
		inPeriod := !h.Timestamp.Before(start)

		var nerrors uint64
		for i := range h.Sources {
			source := &h.Sources[i]
			nerrors += source.Summary.Directory.Errors + source.Summary.Below.Errors

			history, ok := histories[source.Importer]
			if !ok {
				history = &sourceHistory{AnalyticsSource: AnalyticsSource{Importer: source.Importer}}
				histories[source.Importer] = history
			}
			history.Size = source.Summary.Directory.Size + source.Summary.Below.Size
			history.LastSnapshot = h.Timestamp
			history.latest = source.Summary
			history.Files = source.Summary.Directory.Files + source.Summary.Below.Files
			history.sizes = append(history.sizes, sizeAt{h.Timestamp, history.Size, history.Files})
			if inPeriod {
				history.Snapshots++
			}
		}

		if !inPeriod {
			continue
		}

		index := res.intervalAt(h.Timestamp)
		res.Snapshots++
		res.Intervals[index].Snapshots++
		if nerrors > 0 {
			res.WithErrors++
			res.Intervals[index].WithErrors++
		}
		durations = append(durations, h.Duration)
		durationsPerInterval[index] = append(durationsPerInterval[index], h.Duration)
	}
	res.MedianDuration = median(durations)

	sources := make([]*sourceHistory, 0, len(histories))
	for _, history := range histories {
		sources = append(sources, history)
	}
	slices.SortFunc(sources, func(a, b *sourceHistory) int {
		return cmp.Or(
			cmp.Compare(b.Size, a.Size),
			cmp.Compare(a.Importer.Type, b.Importer.Type),
			cmp.Compare(a.Importer.Origin, b.Importer.Origin),
			cmp.Compare(a.Importer.Directory, b.Importer.Directory),
		)
	})

	var sizeAtStart uint64
	hasSizeAtStart := false
	for _, source := range sources {
		if before, ok := source.on(start); ok {
			source.SizeChange = change(before.size, source.Size)
			source.FilesChange = change(before.files, source.Files)
			sizeAtStart += before.size
			hasSizeAtStart = true
		}
		source.setSudden()
		source.setRhythm(now)
		res.Size += source.Size
		res.FileTypes.add(&source.latest)
		res.Sources = append(res.Sources, source.AnalyticsSource)
	}
	if hasSizeAtStart {
		res.SizeChange = change(sizeAtStart, res.Size)
	}

	for i := range res.Intervals {
		interval := &res.Intervals[i]
		interval.MedianDuration = median(durationsPerInterval[i])
		interval.Sizes = make([]uint64, min(len(sources), analyticsMaxSeries))
		for j, source := range sources {
			then, _ := source.on(interval.End)
			size := then.size
			// A snapshot from a clock ahead of ours counts in the last interval.
			if i == count-1 {
				size = source.Size
			}
			if j < analyticsMaxSeries {
				interval.Sizes[j] = size
			} else {
				interval.OtherSize += size
			}
		}
	}

	return res
}

func (f *AnalyticsFileTypes) add(s *vfs.Summary) {
	f.Audio += s.Directory.MIMEAudio + s.Below.MIMEAudio
	f.Video += s.Directory.MIMEVideo + s.Below.MIMEVideo
	f.Image += s.Directory.MIMEImage + s.Below.MIMEImage
	f.Text += s.Directory.MIMEText + s.Below.MIMEText
	f.Application += s.Directory.MIMEApplication + s.Below.MIMEApplication
	f.Other += s.Directory.MIMEOther + s.Below.MIMEOther
}

func change(from, to uint64) *int64 {
	change := int64(min(to, math.MaxInt64)) - int64(min(from, math.MaxInt64))
	return &change
}

// median sorts the durations and returns the middle one, nil when there is none.
func median(durations []time.Duration) *time.Duration {
	if len(durations) == 0 {
		return nil
	}
	slices.Sort(durations)
	middle := len(durations) / 2
	m := durations[middle]
	if len(durations)%2 == 0 {
		m = durations[middle-1] + (m-durations[middle-1])/2
	}
	return &m
}
