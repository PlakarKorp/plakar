package tui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/objects"
	ptesting "github.com/PlakarKorp/plakar/testing"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// renderModel builds an appModel wired to a freshly constructed *Application
// directly (no tea.Program), so View()/Update() can be exercised white-box
// without touching the live terminal.
func renderModel(s *State) appModel {
	return appModel{
		application: &Application{name: "import", state: s},
	}
}

// driveSummaryState returns a state in progress mode (gotSummary + total),
// having processed a handful of files/dirs.
func driveSummaryState() *State {
	s := newApplicationState()
	s.Update(Event{Type: "workflow.start", Snapshot: objects.MAC{0xde, 0xad, 0xbe, 0xef},
		Data: map[string]any{"workflow": "import"}})
	s.startTime = time.Now().Add(-5 * time.Second)
	s.Update(Event{Type: "snapshot.import.start"})
	s.Update(Event{
		Type: "fs.summary",
		Data: map[string]any{
			"files":       uint64(10),
			"directories": uint64(3),
			"symlinks":    uint64(1),
			"xattrs":      uint64(0),
			"size":        uint64(4096),
		},
	})
	s.Update(Event{Type: "directory", Data: map[string]any{}})
	s.Update(Event{Type: "directory.ok"})
	s.Update(Event{Type: "path", Data: map[string]any{"path": "/var/log/system.log"}})
	s.Update(Event{Type: "path.ok"})
	s.Update(Event{Type: "file.ok", Data: map[string]any{"fileinfo": objects.FileInfo{Lsize: 2048}}})
	return s
}

func TestRenderView_ProgressModeShowsETA(t *testing.T) {
	t.Parallel()
	// driveSummaryState has bytes processed over several seconds, so the
	// whole-run average yields an ETA on the bar line.
	s := driveSummaryState()
	m := renderModel(s)
	m.width = 80
	m.height = 24
	out := m.View()
	if !strings.Contains(out, "ETA") {
		t.Fatalf("progress mode should render an ETA, got:\n%s", out)
	}
}

func TestRenderView_ShowsPhaseWhenNoCurrentPath(t *testing.T) {
	t.Parallel()
	s := driveSummaryState()
	// Enter a later phase that clears the current path (as the VFS/index/commit
	// stages do). The phase label must still appear on line 1.
	s.Update(Event{Type: "snapshot.vfs.start"}) // sets phase "building VFS", clears lastItem
	if s.lastItem != "" {
		t.Fatalf("precondition: vfs.start should clear lastItem, got %q", s.lastItem)
	}
	m := renderModel(s)
	m.width = 80
	m.height = 24
	out := m.View()
	if !strings.Contains(out, "building VFS") {
		t.Fatalf("expected the phase label on line 1 when there is no current path, got:\n%s", out)
	}
}

// summaryOnlyState has a byte total but nothing processed yet (bytesDone == 0).
func summaryOnlyState() *State {
	s := newApplicationState()
	s.Update(Event{Type: "workflow.start", Snapshot: objects.MAC{0xde, 0xad, 0xbe, 0xef},
		Data: map[string]any{"workflow": "import"}})
	s.startTime = time.Now().Add(-5 * time.Second)
	s.Update(Event{Type: "snapshot.import.start"})
	s.Update(Event{Type: "fs.summary", Data: map[string]any{
		"files": uint64(10), "directories": uint64(3), "symlinks": uint64(1),
		"xattrs": uint64(0), "size": uint64(4096),
	}})
	return s
}

func TestRenderView_ETAComputingBeforeAnyBytes(t *testing.T) {
	t.Parallel()
	s := summaryOnlyState() // nothing processed yet, no rate sampled
	m := renderModel(s)
	m.width = 80
	m.height = 24
	out := m.View()
	if !strings.Contains(out, "ETA …") {
		t.Fatalf("with zero bytes processed the ETA should read \"ETA …\", got:\n%s", out)
	}
	if strings.Contains(out, "stalled") {
		t.Fatalf("startup must not report stalled, got:\n%s", out)
	}
}

func TestRenderView_ETAStalledWhenNoProgress(t *testing.T) {
	t.Parallel()
	// A long time has elapsed with no bytes moved — nothing to project from,
	// so ETA is --stalled--.
	s := summaryOnlyState()
	s.startTime = time.Now().Add(-30 * time.Second)
	m := renderModel(s)
	m.width = 80
	m.height = 24
	out := m.View()
	if !strings.Contains(out, "--stalled--") {
		t.Fatalf("stale rate with no progress should render \"--stalled--\", got:\n%s", out)
	}
}

func TestRenderView_ETAFromAverageRate(t *testing.T) {
	t.Parallel()
	// No sampler rate, but a healthy amount of bytes has moved over several
	// seconds; the ETA must compute from the whole-run average, not stall.
	s := newApplicationState()
	s.Update(Event{Type: "workflow.start", Snapshot: objects.MAC{0xde, 0xad, 0xbe, 0xef},
		Data: map[string]any{"workflow": "import"}})
	s.startTime = time.Now().Add(-5 * time.Second)
	s.Update(Event{Type: "fs.summary", Data: map[string]any{
		"files": uint64(10), "directories": uint64(1), "symlinks": uint64(0),
		"xattrs": uint64(0), "size": uint64(100 << 20), // 100 MiB total
	}})
	s.Update(Event{Type: "file.ok", Data: map[string]any{ // 20 MiB done
		"fileinfo": objects.FileInfo{Lsize: 20 << 20}}})
	m := renderModel(s)
	m.width = 80
	m.height = 24
	out := m.View()
	if strings.Contains(out, "stalled") || strings.Contains(out, "ETA …") {
		t.Fatalf("with real progress but no sampler rate, ETA should compute from the average, got:\n%s", out)
	}
	if !strings.Contains(out, "ETA") {
		t.Fatalf("expected an ETA, got:\n%s", out)
	}
}

func TestRenderView_ProgressModeNonEmpty(t *testing.T) {
	t.Parallel()
	m := renderModel(driveSummaryState())
	m.width = 80
	m.height = 24
	out := m.View()
	if out == "" {
		t.Fatal("View() returned empty string in progress mode")
	}
	if !strings.Contains(out, "import") {
		t.Fatalf("expected app name in output, got:\n%s", out)
	}
	if !strings.Contains(out, "deadbeef") {
		t.Fatalf("expected snapshot id in output, got:\n%s", out)
	}
}

func TestRenderView_ForceQuitAborted(t *testing.T) {
	t.Parallel()
	m := renderModel(driveSummaryState())
	m.forceQuit = true
	out := m.View()
	if !strings.Contains(out, "aborted") {
		t.Fatalf("forceQuit View should say aborted, got: %q", out)
	}
	if !strings.Contains(out, "import") {
		t.Fatalf("forceQuit View should mention app name, got: %q", out)
	}
}

func TestRenderView_NonProgressMode(t *testing.T) {
	t.Parallel()
	s := newApplicationState()
	s.Update(Event{Type: "workflow.start", Snapshot: objects.MAC{0x01, 0x02, 0x03, 0x04}})
	s.startTime = time.Now().Add(-2 * time.Second)
	s.Update(Event{Type: "snapshot.import.start"})
	s.Update(Event{Type: "path", Data: map[string]any{"path": "/tmp/file.txt"}})
	s.Update(Event{Type: "path.ok"})
	// no fs.summary => non-progress branch
	m := renderModel(s)
	m.width = 100
	m.height = 30
	out := m.View()
	if out == "" {
		t.Fatal("non-progress View() should not be empty")
	}
	if strings.Contains(out, "ETA") {
		t.Fatalf("non-progress mode should not render ETA, got:\n%s", out)
	}
}

func TestRenderView_ZeroWidthPlainOutput(t *testing.T) {
	t.Parallel()
	s := driveSummaryState()
	m := renderModel(s)
	// width=0 forces the plain writeLine path and the height<=0 error fallback
	m.width = 0
	m.height = 0
	out := m.View()
	if out == "" {
		t.Fatal("zero-width View() should still produce output")
	}
}

func TestRenderView_WithErrorsAndHeight(t *testing.T) {
	t.Parallel()
	s := driveSummaryState()
	for i := 0; i < 8; i++ {
		s.Update(Event{
			Type: "path.error",
			Data: map[string]any{"path": "/bad/path", "error": "permission denied"},
		})
	}
	m := renderModel(s)
	m.width = 60
	m.height = 12
	out := m.View()
	if !strings.Contains(out, "permission denied") {
		t.Fatalf("expected errors rendered, got:\n%s", out)
	}
}

func TestRenderView_WithErrorsZeroHeightFallback(t *testing.T) {
	t.Parallel()
	// non-progress + errors + height 0 => the 5-line fallback path
	s := newApplicationState()
	s.Update(Event{Type: "workflow.start", Snapshot: objects.MAC{0xaa}})
	s.startTime = time.Now()
	for i := 0; i < 10; i++ {
		s.Update(Event{Type: "path.error", Data: map[string]any{"path": "/x", "error": "boom"}})
	}
	m := renderModel(s)
	m.width = 40
	m.height = 0
	out := m.View()
	if !strings.Contains(out, "boom") {
		t.Fatalf("expected fallback errors rendered, got:\n%s", out)
	}
}

func TestRenderView_WithLogs(t *testing.T) {
	t.Parallel()
	s := driveSummaryState()
	s.logs = append(s.logs, "[stdout] hello from log")
	m := renderModel(s)
	m.width = 80
	m.height = 24
	out := m.View()
	if !strings.Contains(out, "hello from log") {
		t.Fatalf("expected last log line rendered, got:\n%s", out)
	}
}

func TestRenderView_CompletedPhase(t *testing.T) {
	t.Parallel()
	s := driveSummaryState()
	s.Update(Event{
		Type: "result",
		Data: map[string]any{
			"size":     uint64(1024 * 1024),
			"errors":   uint64(0),
			"duration": 3 * time.Second,
		},
	})
	m := renderModel(s)
	m.width = 80
	m.height = 24
	out := m.View()
	if !strings.Contains(out, "completed") {
		t.Fatalf("expected completed phase in output, got:\n%s", out)
	}
}

// walkTwoFiles feeds s the events a walk of /data, holding two 1 MiB files,
// emits under workflow.
func walkTwoFiles(s *State, workflow string) {
	ev := func(typ string, data map[string]any) {
		s.Update(Event{Type: typ, Workflow: workflow, Data: data})
	}
	ev("fs.summary", map[string]any{
		"files":       uint64(2),
		"directories": uint64(1),
		"symlinks":    uint64(0),
		"xattrs":      uint64(0),
		"size":        uint64(2 << 20),
	})
	ev("path", map[string]any{"path": "/data"})
	ev("directory", nil)
	ev("directory.ok", nil)
	ev("path.ok", nil)
	for _, p := range []string{"/data/a", "/data/b"} {
		ev("path", map[string]any{"path": p})
		ev("file", nil)
		ev("file.ok", map[string]any{"fileinfo": objects.FileInfo{Lsize: 1 << 20}})
		ev("path.ok", nil)
	}
	ev("result", map[string]any{
		"size":     uint64(2 << 20),
		"errors":   uint64(0),
		"duration": time.Second,
	})
}

func startWorkflow(s *State, workflow string) {
	s.Update(Event{Type: "workflow.start", Workflow: workflow, Data: map[string]any{"workflow": workflow}})
}

func renderPlain(s *State) string {
	m := renderModel(s)
	m.width = 80
	m.height = 24
	return ansi.Strip(m.View())
}

func TestRenderView_BackupCheckCountsTheImportOnce(t *testing.T) {
	t.Parallel()
	s := newApplicationState()
	startWorkflow(s, "import")
	startWorkflow(s, "backup")
	walkTwoFiles(s, "backup")
	s.startTime = time.Now().Add(-90 * time.Second)

	startWorkflow(s, "check")
	if out := renderPlain(s); !strings.Contains(out, "checking") {
		t.Errorf("expected checking phase while the check runs, got:\n%s", out)
	}
	walkTwoFiles(s, "check")

	out := renderPlain(s)
	for _, want := range []string{"01:30", "completed", "2.0 MiB", "items 2/2", "tree 1/1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in output, got:\n%s", want, out)
		}
	}
}

func TestRenderView_BackupCheckKeepsCheckErrors(t *testing.T) {
	t.Parallel()
	s := newApplicationState()
	startWorkflow(s, "import")
	startWorkflow(s, "backup")
	walkTwoFiles(s, "backup")
	startWorkflow(s, "check")
	s.Update(Event{Type: "path.error", Workflow: "check",
		Data: map[string]any{"path": "/data/b", "error": "object corrupted"}})

	out := renderPlain(s)
	for _, want := range []string{"errors 1", "/data/b: object corrupted"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in output, got:\n%s", want, out)
		}
	}
}

func TestRenderView_CheckCountsItsOwnWalk(t *testing.T) {
	t.Parallel()
	s := newApplicationState()
	startWorkflow(s, "check")
	walkTwoFiles(s, "check")

	out := renderPlain(s)
	for _, want := range []string{"completed", "2.0 MiB", "items 2/2", "tree 1/1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in output, got:\n%s", want, out)
		}
	}
}

func TestRenderView_NarrowWidthTruncatesPath(t *testing.T) {
	t.Parallel()
	s := driveSummaryState()
	s.lastItem = "/very/deep/nested/directory/structure/with/a/long/file/name.txt"
	m := renderModel(s)
	m.width = 20
	m.height = 10
	out := m.View()
	if out == "" {
		t.Fatal("narrow width View() should produce output")
	}
}

func TestRenderView_WithRealRepoStoreSummary(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	repo, _ := ptesting.GenerateRepository(t, &out, &errb, nil)

	s := driveSummaryState() // workflow "import"
	m := renderModel(s)
	m.repo = repo
	m.width = 100
	m.height = 24
	rendered := m.View()
	// The I/O line shows read (↓) and write (↑) transfer totals, sourced from
	// the live repository trackers when a repo is present.
	if !strings.Contains(rendered, "↓") || !strings.Contains(rendered, "↑") {
		t.Fatalf("expected ↓/↑ I/O line with non-nil repo, got:\n%s", rendered)
	}
}

// --- appModel.Update message dispatch ---

func TestRenderUpdate_WindowSize(t *testing.T) {
	t.Parallel()
	m := renderModel(newApplicationState())
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	got := next.(appModel)
	if got.width != 200 || got.height != 50 {
		t.Fatalf("geometry = %dx%d", got.width, got.height)
	}
	if cmd != nil {
		t.Fatal("WindowSizeMsg should return nil cmd")
	}
}

func TestRenderUpdate_TickRearms(t *testing.T) {
	t.Parallel()
	m := renderModel(driveSummaryState())
	_, cmd := m.Update(tickMsg{})
	if cmd == nil {
		t.Fatal("tickMsg should re-arm the tick command")
	}
}

func TestRenderUpdate_CtrlCSetsForceQuit(t *testing.T) {
	t.Parallel()
	m := renderModel(newApplicationState())
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !next.(appModel).forceQuit {
		t.Fatal("ctrl+c should set forceQuit")
	}
	if cmd == nil {
		t.Fatal("ctrl+c should return an interrupt command")
	}
}

func TestRenderUpdate_OtherKeyIsNoOp(t *testing.T) {
	t.Parallel()
	m := renderModel(newApplicationState())
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if next.(appModel).forceQuit {
		t.Fatal("plain 'q' should not force quit in this model")
	}
	if cmd != nil {
		t.Fatal("unhandled key should yield nil cmd")
	}
}

func TestRenderUpdate_EventsClosedQuits(t *testing.T) {
	t.Parallel()
	m := renderModel(newApplicationState())
	_, cmd := m.Update(eventsClosedMsg{})
	if cmd == nil {
		t.Fatal("eventsClosedMsg should return tea.Quit")
	}
}

func TestRenderUpdate_CancelledForceQuits(t *testing.T) {
	t.Parallel()
	m := renderModel(newApplicationState())
	next, cmd := m.Update(cancelledMsg{err: context_errStub()})
	if !next.(appModel).forceQuit {
		t.Fatal("cancelledMsg should set forceQuit")
	}
	if cmd == nil {
		t.Fatal("cancelledMsg should return a quit cmd")
	}
}

func TestRenderUpdate_QuitMsg(t *testing.T) {
	t.Parallel()
	m := renderModel(newApplicationState())
	_, cmd := m.Update(tea.QuitMsg{})
	if cmd == nil {
		t.Fatal("QuitMsg should return tea.Quit")
	}
}

func TestRenderUpdate_DToggleDebug(t *testing.T) {
	t.Parallel()
	m := renderModel(newApplicationState())
	if m.debug {
		t.Fatal("debug should start off")
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	if !next.(appModel).debug {
		t.Fatal("pressing d should enable debug")
	}
	next, _ = next.(appModel).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	if next.(appModel).debug {
		t.Fatal("pressing d again should disable debug")
	}
}

func TestStateSampleIO_Activity(t *testing.T) {
	t.Parallel()
	s := newApplicationState()
	t0 := s.startTime

	// Nothing transferred yet: both sides report none.
	if r, w := s.sampleIO(0, 0, t0); r != ioNone || w != ioNone {
		t.Fatalf("initial activity = %v/%v, want none/none", r, w)
	}
	// Both advance: moving.
	if r, w := s.sampleIO(100, 50, t0.Add(time.Second)); r != ioMoving || w != ioMoving {
		t.Fatalf("after movement = %v/%v, want moving/moving", r, w)
	}
	// No further movement, well past the window: idle (but not none — they moved).
	if r, w := s.sampleIO(100, 50, t0.Add(10*time.Second)); r != ioIdle || w != ioIdle {
		t.Fatalf("after idle = %v/%v, want idle/idle", r, w)
	}
}

func TestRateSampler_WallClockDist(t *testing.T) {
	t.Parallel()
	var rs rateSampler
	t0 := time.Now()

	// First observation only seeds; no sample yet.
	rs.observe(0, t0)
	if d := rs.dist(); d.n != 0 {
		t.Fatalf("no samples expected after seed, got n=%d", d.n)
	}
	// +10 MiB over each 1s interval => 10 MiB/s.
	const mib = 1 << 20
	rs.observe(10*mib, t0.Add(1*time.Second))
	rs.observe(20*mib, t0.Add(2*time.Second))
	rs.observe(30*mib, t0.Add(3*time.Second))

	d := rs.dist()
	if d.n != 3 {
		t.Fatalf("n = %d, want 3", d.n)
	}
	// Fixed-cadence sampling keeps this at the true wall-clock rate; a burst
	// clustered in one interval can't exceed it.
	if d.avg < 9.5*mib || d.avg > 10.5*mib {
		t.Fatalf("avg = %.0f, want ~10 MiB/s", d.avg)
	}
	if d.max > 10.5*mib {
		t.Fatalf("max = %.0f, must not exceed wall-clock rate", d.max)
	}
	// Below the interval, no new sample is recorded.
	rs.observe(30*mib+123, t0.Add(3*time.Second+10*time.Millisecond))
	if d2 := rs.dist(); d2.n != 3 {
		t.Fatalf("sub-interval observe should not add a sample, n=%d", d2.n)
	}
}

func context_errStub() error { return errStubError{} }

type errStubError struct{}

func (errStubError) Error() string { return "stub cancelled" }

// --- pure helpers ---

func TestHelperHumanDuration(t *testing.T) {
	t.Parallel()
	if got := humanDuration(90 * time.Second); got != "01:30" {
		t.Fatalf("humanDuration(90s) = %q, want 01:30", got)
	}
	if got := humanDuration(3661 * time.Second); got != "01:01:01" {
		t.Fatalf("humanDuration(3661s) = %q, want 01:01:01", got)
	}
	if got := humanDuration(-5 * time.Second); got != "00:00" {
		t.Fatalf("humanDuration(neg) = %q, want 00:00", got)
	}
}

func TestHelperFmtETA(t *testing.T) {
	t.Parallel()
	if got := fmtETA(0); got != "" {
		t.Fatalf("fmtETA(0) = %q, want empty", got)
	}
	if got := fmtETA(45 * time.Second); got != "45s" {
		t.Fatalf("fmtETA(45s) = %q, want 45s", got)
	}
	if got := fmtETA(90 * time.Second); got != "1m30s" {
		t.Fatalf("fmtETA(90s) = %q, want 1m30s", got)
	}
	if got := fmtETA(3*time.Hour + 5*time.Minute); got != "3h05m" {
		t.Fatalf("fmtETA(3h05m) = %q, want 3h05m", got)
	}
}

func TestHelperFormatBytes(t *testing.T) {
	t.Parallel()
	if got := formatBytes(0); got != "0 B" {
		t.Fatalf("formatBytes(0) = %q", got)
	}
	if got := formatBytes(-1); got != "0 B" {
		t.Fatalf("formatBytes(-1) = %q", got)
	}
	if got := formatBytes(1024); !strings.Contains(got, "KiB") {
		t.Fatalf("formatBytes(1024) = %q, want KiB", got)
	}
}

func TestHelperErrAndFmtNewReuse(t *testing.T) {
	t.Parallel()
	if got := err(3); !strings.Contains(got, "3") {
		t.Fatalf("err(3) = %q, want to contain 3", got)
	}
	if got := fmtNewReuse(5, 10, false); !strings.Contains(got, "5") || strings.Contains(got, "/") {
		t.Fatalf("fmtNewReuse no-progress = %q", got)
	}
	if got := fmtNewReuse(5, 10, true); !strings.Contains(got, "5") || !strings.Contains(got, "10") {
		t.Fatalf("fmtNewReuse progress = %q", got)
	}
}

func TestHelperTruncateLeft(t *testing.T) {
	t.Parallel()
	if got := truncateLeft("hello", 0); got != "" {
		t.Fatalf("truncateLeft maxW=0 = %q", got)
	}
	if got := truncateLeft("hello", 10); got != "hello" {
		t.Fatalf("truncateLeft fits = %q", got)
	}
	if got := truncateLeft("hello world", 2); got != ".." {
		t.Fatalf("truncateLeft maxW<=3 = %q, want ..", got)
	}
	got := truncateLeft("abcdefghij", 6)
	if !strings.HasPrefix(got, "...") {
		t.Fatalf("truncateLeft = %q, want ... prefix", got)
	}
}

func TestHelperShortenPathTailMax(t *testing.T) {
	t.Parallel()
	if got := shortenPathTailMax("", 10); got != "" {
		t.Fatalf("empty path = %q", got)
	}
	if got := shortenPathTailMax("/a/b/c", 0); got != "" {
		t.Fatalf("maxW=0 = %q", got)
	}
	if got := shortenPathTailMax("/a/b", 100); got != "/a/b" {
		t.Fatalf("fits = %q, want /a/b", got)
	}
	// must drop leading components -> ".../" prefix
	got := shortenPathTailMax("/very/long/path/to/some/file.txt", 15)
	if !strings.Contains(got, "...") {
		t.Fatalf("shortenPathTailMax narrow = %q, want ... prefix", got)
	}
	// only file fits, filename itself must truncate
	got2 := shortenPathTailMax("/dir/averylongfilenamehere.txt", 8)
	if got2 == "" {
		t.Fatalf("shortenPathTailMax tiny width returned empty")
	}
}

// --- app.go: newApplication / Stop ---

func TestNewApplicationUnknownNameReturnsNil(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	_, ctx := ptesting.GenerateRepository(t, &out, &errb, nil)
	if app := newApplication(ctx, "totally-unknown", nil); app != nil {
		t.Fatal("unknown application name should return nil")
	}
}

func TestDisplayName(t *testing.T) {
	t.Parallel()
	// The export workflow is only ever driven by `restore`, so it is labelled
	// "restore"; import is labelled "backup"; anything else passes through.
	if got := displayName("export"); got != "restore" {
		t.Fatalf("displayName(export) = %q, want restore", got)
	}
	if got := displayName("import"); got != "backup" {
		t.Fatalf("displayName(import) = %q, want backup", got)
	}
	if got := displayName("check"); got != "check" {
		t.Fatalf("displayName(check) = %q, want check (passthrough)", got)
	}
}

func TestApplicationStopNil(t *testing.T) {
	t.Parallel()
	var app *Application
	// Should be a safe no-op.
	app.Stop()
}

// --- model.go: newGenericModel / Init ---

func TestNewGenericModelAndInit(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	repo, ctx := ptesting.GenerateRepository(t, &out, &errb, nil)

	app := &Application{name: "import", ctx: ctx, state: newApplicationState()}
	model := newGenericModel(ctx, app, repo)
	am, ok := model.(appModel)
	if !ok {
		t.Fatalf("newGenericModel returned %T, want appModel", model)
	}
	if am.application != app || am.repo != repo {
		t.Fatal("newGenericModel did not wire application/repo")
	}
	cmd := am.Init()
	if cmd == nil {
		t.Fatal("Init() should return a batched command")
	}
}

func TestTickReturnsCommand(t *testing.T) {
	t.Parallel()
	if tick() == nil {
		t.Fatal("tick() should return a non-nil cmd")
	}
}

func TestWaitForCancelFiresOnCtxDone(t *testing.T) {
	t.Parallel()
	var out, errb bytes.Buffer
	_, ctx := ptesting.GenerateRepository(t, &out, &errb, nil)

	cmd := waitForCancel(ctx)
	if cmd == nil {
		t.Fatal("waitForCancel should return a cmd")
	}

	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()

	// cancel the context so the waiter unblocks
	ctx.Cancel(errStubError{})

	select {
	case msg := <-done:
		if _, ok := msg.(cancelledMsg); !ok {
			t.Fatalf("waitForCancel produced %T, want cancelledMsg", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waitForCancel did not fire after context cancel")
	}
}
