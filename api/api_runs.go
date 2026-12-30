package api

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/plakar/cached"
	"github.com/PlakarKorp/plakar/reporting"
)

const (
	runsMaxLimit = 100

	// A prune may remove thousands of snapshots.
	runMaxSnapshots = 50
)

var runTypes = []string{"backup", "check", "restore", "sync", "rm", "prune"}

type RunSnapshot struct {
	ID string `json:"id"`

	// Whether the snapshot is still in the store.
	Exists bool `json:"exists"`
}

type RunBackup struct {
	Origin      string `json:"origin"`
	Root        string `json:"root"`
	Files       uint64 `json:"files"`
	Directories uint64 `json:"directories"`
	Size        uint64 `json:"size"`
	Written     int64  `json:"written"`
}

type Run struct {
	ID        int64               `json:"id"`
	Type      string              `json:"type"`
	Status    reporting.RunStatus `json:"status"`
	Timestamp time.Time           `json:"timestamp"`
	Took      time.Duration       `json:"took"`
	Target    string              `json:"target"`
	Error     string              `json:"error"`
	Errors    uint64              `json:"errors"`

	// The first runMaxSnapshots snapshots, out of SnapshotsTotal.
	Snapshots      []RunSnapshot `json:"snapshots"`
	SnapshotsTotal int           `json:"snapshots_total"`

	// Nil unless a backup went through.
	Backup *RunBackup `json:"backup"`
}

func (ui *uiserver) repositoryRuns(w http.ResponseWriter, r *http.Request) error {
	offset, err := QueryParamToUint32(r, "offset", 0, 0)
	if err != nil {
		return err
	}
	limit, err := QueryParamToUint32(r, "limit", 1, 50)
	if err != nil {
		return err
	}
	if limit > runsMaxLimit {
		return parameterError("limit", BadNumber, ErrNumberOutOfRange)
	}
	runType, _, err := QueryParamToString(r, "type")
	if err != nil {
		return err
	}
	if runType != "" && !slices.Contains(runTypes, runType) {
		return parameterError("type", InvalidArgument, ErrInvalidRunType)
	}
	problems := false
	if str := r.URL.Query().Get("problems"); str != "" {
		if problems, err = strconv.ParseBool(str); err != nil {
			return parameterError("problems", InvalidArgument, err)
		}
	}

	db, err := reporting.OpenReportDB(ui.ctx.CacheDir)
	if err != nil {
		return err
	}
	defer db.Close()

	runs, total, err := db.Runs(ui.repository.CacheID(), reporting.RunFilter{
		Type:     runType,
		Problems: problems,
		Offset:   int(offset),
		Limit:    int(limit),
	})
	if err != nil {
		return err
	}

	// A store out of reach is when its runs are the most useful: go on with
	// the snapshots known so far.
	if !ui.norefresh {
		if _, err := cached.RebuildStateFromStore(ui.ctx, ui.repository.CacheID(), ui.ctx.StoreConfig, false); err != nil {
			ui.ctx.GetLogger().Warn("runs: %s", err)
		}
	}
	existing := make(map[objects.MAC]struct{})
	for snapshotID, err := range ui.repository.ListSnapshots() {
		if err != nil {
			ui.ctx.GetLogger().Warn("runs: %s", err)
			continue
		}
		existing[snapshotID] = struct{}{}
	}

	res := Items[Run]{Total: total, Items: make([]Run, 0, len(runs))}
	for _, run := range runs {
		res.Items = append(res.Items, newRun(run, existing))
	}
	return json.NewEncoder(w).Encode(res)
}

func newRun(run *reporting.Run, existing map[objects.MAC]struct{}) Run {
	res := Run{
		ID:        run.ID,
		Type:      run.Type,
		Status:    run.Status,
		Timestamp: run.Timestamp,
		Took:      run.Took,
		Target:    run.Target,
		Error:     run.Error,
		Snapshots: make([]RunSnapshot, 0),
	}
	if run.Report == nil {
		return res
	}

	var ids [][]byte
	switch report := run.Report; {
	case report.Backup != nil:
		backup := report.Backup
		res.Errors = backup.Errors
		res.Backup = &RunBackup{
			Origin:      backup.Origin,
			Root:        backup.Root,
			Files:       backup.Content.Files,
			Directories: backup.Content.Directories,
			Size:        backup.LogicalSize,
			Written:     backup.Store.BytesWritten,
		}
		ids = append(ids, backup.SnapshotID)
	case report.Check != nil:
		res.Errors = report.Check.Errors
		for _, check := range report.Check.Checks {
			ids = append(ids, check.SnapshotID)
		}
	case report.Restore != nil:
		res.Errors = report.Restore.Errors
		ids = append(ids, report.Restore.SnapshotID)
	case report.Sync != nil:
		res.Errors = report.Sync.Errors
		for _, sync := range report.Sync.Syncs {
			ids = append(ids, sync.SnapshotID)
		}
	case report.Rm != nil:
		res.Errors = report.Rm.Errors
		ids = report.Rm.SnapshotIDs
	case report.Prune != nil:
		res.Errors = report.Prune.Errors
		ids = report.Prune.SnapshotIDs
	}

	res.SnapshotsTotal = len(ids)
	for _, id := range ids[:min(len(ids), runMaxSnapshots)] {
		var mac objects.MAC
		copy(mac[:], id)
		_, exists := existing[mac]
		res.Snapshots = append(res.Snapshots, RunSnapshot{ID: hex.EncodeToString(id), Exists: exists})
	}
	return res
}
