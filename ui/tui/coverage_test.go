package tui

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/events"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/PlakarKorp/plakar/ui"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/google/uuid"
)

// --- displayName / newApplication ---

func TestDisplayName_AllWorkflows(t *testing.T) {
	cases := map[string]string{
		"import":      "backup",
		"export":      "restore",
		"synchronize": "sync",
		"check":       "check",
		"maintenance": "maintenance", // unknown workflows pass through unchanged
	}
	for in, want := range cases {
		if got := displayName(in); got != want {
			t.Errorf("displayName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestApplicationStop_WaitsForDone(t *testing.T) {
	done := make(chan struct{})
	close(done)
	app := &Application{done: done, state: newApplicationState()}
	app.Stop() // no program: returns as soon as done is closed
}

// --- iostats recording (sync totals) ---

func TestStateUpdate_IOStatsSourceAndStore(t *testing.T) {
	s := newApplicationState()

	s.Update(Event{Type: "iostats", Data: map[string]any{
		"scope": "source-storage",
		"r":     map[string]any{"total": int64(1234)},
		"w":     map[string]any{"total": int64(99)},
	}})
	if s.sourceRead != 1234 {
		t.Fatalf("sourceRead = %d, want 1234", s.sourceRead)
	}
	if s.storeWrite != 0 {
		t.Fatalf("source-storage scope must not touch storeWrite, got %d", s.storeWrite)
	}

	s.Update(Event{Type: "iostats", Data: map[string]any{
		"scope": "storage",
		"r":     map[string]any{"total": uint64(7)},
		"w":     map[string]any{"total": uint64(5678)},
	}})
	if s.storeWrite != 5678 {
		t.Fatalf("storeWrite = %d, want 5678", s.storeWrite)
	}
	if s.sourceRead != 1234 {
		t.Fatalf("storage scope must not touch sourceRead, got %d", s.sourceRead)
	}

	// float64 totals (e.g. after a JSON round-trip) are accepted too.
	s.Update(Event{Type: "iostats", Data: map[string]any{
		"scope": "source-storage",
		"r":     map[string]any{"total": float64(4096)},
	}})
	if s.sourceRead != 4096 {
		t.Fatalf("sourceRead from float64 = %d, want 4096", s.sourceRead)
	}
}

func TestStateUpdate_IOStatsMalformedYieldsZero(t *testing.T) {
	s := newApplicationState()
	s.sourceRead, s.storeWrite = 10, 20

	// Missing direction map and unsupported total type both read as 0.
	s.Update(Event{Type: "iostats", Data: map[string]any{"scope": "source-storage"}})
	if s.sourceRead != 0 {
		t.Fatalf("missing r map: sourceRead = %d, want 0", s.sourceRead)
	}
	s.Update(Event{Type: "iostats", Data: map[string]any{
		"scope": "storage",
		"w":     map[string]any{"total": "lots"},
	}})
	if s.storeWrite != 0 {
		t.Fatalf("string total: storeWrite = %d, want 0", s.storeWrite)
	}

	// Unknown scopes are ignored.
	s.sourceRead, s.storeWrite = 1, 2
	s.Update(Event{Type: "iostats", Data: map[string]any{
		"scope": "cache",
		"r":     map[string]any{"total": int64(999)},
		"w":     map[string]any{"total": int64(999)},
	}})
	if s.sourceRead != 1 || s.storeWrite != 2 {
		t.Fatalf("unknown scope changed totals: read=%d write=%d", s.sourceRead, s.storeWrite)
	}
}

func TestStateUpdate_NestedWorkflowStartKeepsFirstWorkflow(t *testing.T) {
	s := newApplicationState()
	s.Update(Event{Type: "workflow.start", Data: map[string]any{"workflow": "import"}})
	s.Update(Event{Type: "workflow.start", Data: map[string]any{"workflow": "backup"}})
	if s.workflow != "import" {
		t.Fatalf("workflow = %q, want the first one (import)", s.workflow)
	}
}

// --- formatting helpers ---

func TestCompactBytes_Units(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{-5, "0B"},
		{0, "0B"},
		{512, "512B"},
		{1023, "1023B"},
		{1024, "1.0K"},
		{1536, "1.5K"},
		{200 * 1024, "200K"},
		{5 * 1024 * 1024, "5.0M"},
	}
	for _, c := range cases {
		if got := compactBytes(c.in); got != c.want {
			t.Errorf("compactBytes(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestClampLine(t *testing.T) {
	if got := clampLine("abcdef", 0); got != "abcdef" {
		t.Errorf("w=0 should leave line untouched, got %q", got)
	}
	if got := clampLine("abc", 10); got != "abc" {
		t.Errorf("short line should be untouched, got %q", got)
	}
	if got := clampLine("abcdef", 2); got != ".." {
		t.Errorf("w=2 should be all dots, got %q", got)
	}
	got := clampLine("abcdefghij", 6)
	if got != "...hij" {
		t.Errorf("clampLine keeps the tail: got %q, want %q", got, "...hij")
	}
}

func TestRenderBar_NoColorASCII(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	if got := renderBar(10, 0.5, 0); got != "[****    ]" {
		t.Errorf("half bar = %q", got)
	}
	if got := renderBar(10, 2, 0); got != "[********]" {
		t.Errorf("ratio > 1 must clamp to full: %q", got)
	}
	if got := renderBar(10, -1, 0); got != "[        ]" {
		t.Errorf("ratio < 0 must clamp to empty: %q", got)
	}
	// Degenerate widths still yield a 1-cell interior.
	if got := renderBar(0, 1, 0); got != "[*]" {
		t.Errorf("width 0 full bar = %q", got)
	}
}

func TestRenderBar_ColorCellsAddUp(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	bar := renderBar(10, 0.5, 0.5)
	if w := lipgloss.Width(bar); w != 10 {
		t.Fatalf("bar width = %d, want 10", w)
	}
	if n := strings.Count(bar, "█"); n != 5 {
		t.Fatalf("filled cells = %d, want 5", n)
	}
	if n := strings.Count(bar, "░"); n != 5 {
		t.Fatalf("empty cells = %d, want 5", n)
	}
	if bar := renderBar(4, 0, 0); strings.Count(bar, "░") != 4 || strings.Contains(bar, "█") {
		t.Fatalf("empty bar = %q", bar)
	}
}

func TestShortenPathTailMax_EdgeCases(t *testing.T) {
	if got := shortenPathTailMax("", 10); got != "" {
		t.Errorf("empty path = %q", got)
	}
	if got := shortenPathTailMax("/a/b", 0); got != "" {
		t.Errorf("maxW 0 = %q", got)
	}
	// A path made only of separators has no components; it is truncated as-is.
	if got := shortenPathTailMax("////////////", 5); got != "...//" {
		t.Errorf("separator-only path = %q", got)
	}
	// File name too long on its own: only the file name is truncated.
	got := shortenPathTailMax("/a/b/verylongfilename.txt", 10)
	if got != ".../...txt" {
		t.Errorf("long file name = %q, want %q", got, ".../...txt")
	}
	if lipgloss.Width(got) > 10 {
		t.Errorf("result %q exceeds maxW", got)
	}
	// No room even for the ".../" prefix.
	if got := shortenPathTailMax("/a/b/verylongfilename.txt", 3); got != "..." {
		t.Errorf("maxW 3 = %q", got)
	}
	// Whole trailing directories are kept while they fit.
	if got := shortenPathTailMax("/usr/local/share/doc/file.txt", 20); got != ".../doc/file.txt" {
		t.Errorf("tail components = %q", got)
	}
}

// --- appModel.Update / Init / tick ---

func TestTickCommandProducesTickMsg(t *testing.T) {
	if _, ok := tick()().(tickMsg); !ok {
		t.Fatal("tick() command should yield a tickMsg")
	}
}

func TestUpdate_TickWhenCompletedFinishesAndQuits(t *testing.T) {
	s := newApplicationState()
	s.phase = "completed"
	m := renderModel(s)
	next, cmd := m.Update(tickMsg{})
	got := next.(appModel)
	if !got.finished {
		t.Fatal("completed phase should mark the model finished")
	}
	if cmd == nil {
		t.Fatal("expected a quit command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("completed tick should return tea.Quit")
	}
	if v := got.View(); v != "" {
		t.Fatalf("finished model must render nothing, got %q", v)
	}
}

// --- View: per-workflow I/O lines and debug panel ---

func repoModel(t *testing.T, workflow string) appModel {
	t.Helper()
	var out, errb bytes.Buffer
	repo, _ := ptesting.GenerateRepository(t, &out, &errb, nil)
	s := driveSummaryState()
	s.workflow = workflow
	m := renderModel(s)
	m.repo = repo
	m.width = 120
	m.height = 40
	return m
}

func TestView_ExportShowsStoreAndTarget(t *testing.T) {
	m := repoModel(t, "export")
	out := m.View()
	if !strings.Contains(out, "store ↓") || !strings.Contains(out, "target ↑") {
		t.Fatalf("restore I/O line should read store and write target:\n%s", out)
	}
}

func TestView_CheckIsReadOnly(t *testing.T) {
	m := repoModel(t, "check")
	out := m.View()
	if !strings.Contains(out, "store ↓") {
		t.Fatalf("check should show store reads:\n%s", out)
	}
	if strings.Contains(out, "↑") {
		t.Fatalf("check only reads; no write side expected:\n%s", out)
	}
}

func TestView_SyncUsesIOStatsTotals(t *testing.T) {
	m := repoModel(t, "synchronize")
	m.application.state.Update(Event{Type: "iostats", Data: map[string]any{
		"scope": "source-storage", "r": map[string]any{"total": int64(2048)},
	}})
	m.application.state.Update(Event{Type: "iostats", Data: map[string]any{
		"scope": "storage", "w": map[string]any{"total": int64(1024)},
	}})
	out := m.View()
	if !strings.Contains(out, "source ↓ 2.0K") || !strings.Contains(out, "peer ↑ 1.0K") {
		t.Fatalf("sync I/O line should show source/peer totals:\n%s", out)
	}
}

func TestView_DebugPanel(t *testing.T) {
	m := repoModel(t, "import")
	m.debug = true
	out := m.View()
	for _, want := range []string{"debug", "throughput distribution", "source ↓ read", "store ↑ write"} {
		if !strings.Contains(out, want) {
			t.Fatalf("debug panel missing %q:\n%s", want, out)
		}
	}

	// Without a repository there is nothing to measure: no panel.
	m2 := renderModel(driveSummaryState())
	m2.debug = true
	m2.width = 120
	if strings.Contains(m2.View(), "throughput distribution") {
		t.Fatal("debug panel should be omitted without a repository")
	}
}

// --- error tail ---

func errorsModel(n int) appModel {
	s := newApplicationState()
	s.snapshotID = "deadbeef"
	for i := 0; i < n; i++ {
		s.errors = append(s.errors, "err-"+string(rune('a'+i)))
	}
	m := renderModel(s)
	m.width = 80
	return m
}

func TestWriteErrorTail_TruncatesWithPointer(t *testing.T) {
	m := errorsModel(10)
	var b strings.Builder
	m.writeErrorTail(&b, 5) // 3 lines reserved => 2 errors shown
	out := b.String()
	if !strings.Contains(out, "err-i") || !strings.Contains(out, "err-j") {
		t.Fatalf("most recent errors should be shown:\n%s", out)
	}
	if strings.Contains(out, "err-h") {
		t.Fatalf("only the last two errors fit:\n%s", out)
	}
	if !strings.Contains(out, "plakar info -errors deadbeef") {
		t.Fatalf("truncated tail should point to the full list:\n%s", out)
	}
}

func TestWriteErrorTail_FitsWithoutPointer(t *testing.T) {
	m := errorsModel(2)
	var b strings.Builder
	m.writeErrorTail(&b, 100)
	out := b.String()
	if !strings.Contains(out, "err-a") || !strings.Contains(out, "err-b") {
		t.Fatalf("all errors should be shown:\n%s", out)
	}
	if strings.Contains(out, "truncated") {
		t.Fatalf("no truncation notice when everything fits:\n%s", out)
	}
}

func TestWriteErrorTail_NoBudget(t *testing.T) {
	m := errorsModel(4)
	for _, budget := range []int{0, 3, -1} {
		var b strings.Builder
		m.writeErrorTail(&b, budget)
		if b.Len() != 0 {
			t.Fatalf("budget %d should print nothing, got %q", budget, b.String())
		}
	}
}

// --- switchWriter ---

func TestSwitchWriter_FallbackLineBuffered(t *testing.T) {
	var fb bytes.Buffer
	w := &switchWriter{tui: &tui{}, stream: "stdout", fallback: &fb}

	n, err := w.Write([]byte("hello\nwor"))
	if err != nil || n != len("hello\nwor") {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if fb.String() != "hello\n" {
		t.Fatalf("partial line must be held back, got %q", fb.String())
	}
	w.Write([]byte("ld\n"))
	if fb.String() != "hello\nworld\n" {
		t.Fatalf("fallback = %q", fb.String())
	}
}

func TestSwitchWriter_RoutesToAppLogsWhileRunning(t *testing.T) {
	var fb bytes.Buffer
	app := &Application{state: newApplicationState(), prog: tea.NewProgram(appModel{})}
	w := &switchWriter{tui: &tui{app: app}, stream: "stderr", fallback: &fb}

	w.Write([]byte("one\ntwo\n"))
	if fb.Len() != 0 {
		t.Fatalf("nothing should reach the fallback while the app runs, got %q", fb.String())
	}
	want := []string{"[stderr] one", "[stderr] two"}
	if len(app.state.logs) != 2 || app.state.logs[0] != want[0] || app.state.logs[1] != want[1] {
		t.Fatalf("logs = %q, want %q", app.state.logs, want)
	}
}

// --- tui (ui.UI implementation) ---

func TestTui_StdoutStderrWriters(t *testing.T) {
	u := New(appcontext.NewAppContext())
	so, ok := u.Stdout().(*switchWriter)
	if !ok || so.stream != "stdout" || so.fallback != os.Stdout {
		t.Fatalf("Stdout writer = %+v", so)
	}
	se, ok := u.Stderr().(*switchWriter)
	if !ok || se.stream != "stderr" || se.fallback != os.Stderr {
		t.Fatalf("Stderr writer = %+v", se)
	}
}

func TestTui_SetRepositoryAndStop(t *testing.T) {
	var out, errb bytes.Buffer
	repo, _ := ptesting.GenerateRepository(t, &out, &errb, nil)

	tu := New(appcontext.NewAppContext()).(*tui)
	tu.SetRepository(repo)
	if tu.repo != repo {
		t.Fatal("SetRepository should store the repository")
	}

	done := make(chan struct{})
	close(done)
	tu.app = &Application{done: done, state: newApplicationState()}
	tu.Stop()
	if !tu.cancel.Load() {
		t.Fatal("Stop should mark the tui cancelled")
	}
	if tu.app != nil {
		t.Fatal("Stop should drop the running application")
	}
}

func TestTui_RunPassesThroughUnknownWorkflowAndEndsOnClose(t *testing.T) {
	ctx := appcontext.NewAppContext()
	ctx.Silent = true
	tu := New(ctx).(*tui)
	if err := tu.Run(); err != nil {
		t.Fatal(err)
	}

	bus := ctx.Events()
	bus.Publish(&events.Event{Type: "workflow.start", Data: map[string]any{"workflow": "maintenance"}})
	bus.Publish(&events.Event{Type: "workflow.end", Data: map[string]any{"workflow": "maintenance"}})
	bus.Close()

	if err := waitErr(t, tu); err != nil {
		t.Fatalf("Wait = %v, want nil", err)
	}
	if tu.app != nil {
		t.Fatal("no application should be started for an unknown workflow")
	}
}

func runWithFinishedApp(t *testing.T, appErr error) (*tui, *events.EventsBUS, uuid.UUID) {
	t.Helper()
	ctx := appcontext.NewAppContext()
	ctx.Silent = true
	tu := New(ctx).(*tui)

	job := uuid.New()
	done := make(chan struct{})
	close(done) // program already exited
	tu.app = &Application{job: job, done: done, err: appErr, state: newApplicationState()}

	if err := tu.Run(); err != nil {
		t.Fatal(err)
	}
	return tu, ctx.Events(), job
}

func TestTui_RunReportsUserAbort(t *testing.T) {
	tu, bus, job := runWithFinishedApp(t, tea.ErrInterrupted)
	bus.Publish(&events.Event{Type: "path", Job: job, Data: map[string]any{"path": "/x"}})
	bus.Publish(&events.Event{Type: "workflow.end", Job: job})
	bus.Close()

	if err := waitErr(t, tu); !errors.Is(err, ui.ErrUserAbort) {
		t.Fatalf("Wait = %v, want ui.ErrUserAbort", err)
	}
}

func TestTui_RunReportsProgramError(t *testing.T) {
	boom := errors.New("boom")
	tu, bus, job := runWithFinishedApp(t, boom)
	bus.Publish(&events.Event{Type: "path", Job: job, Data: map[string]any{"path": "/x"}})
	// A second event must not report the error twice.
	bus.Publish(&events.Event{Type: "path", Job: job, Data: map[string]any{"path": "/y"}})
	bus.Publish(&events.Event{Type: "workflow.end", Job: job})
	bus.Close()

	if err := waitErr(t, tu); !errors.Is(err, boom) {
		t.Fatalf("Wait = %v, want %v", err, boom)
	}
}

func TestTui_RunStopsAppWhenEventsClose(t *testing.T) {
	tu, bus, _ := runWithFinishedApp(t, nil)
	bus.Close() // no workflow.end: the app is stopped on close

	if err := waitErr(t, tu); err != nil {
		t.Fatalf("Wait = %v, want nil", err)
	}
}

func waitErr(t *testing.T, tu *tui) error {
	t.Helper()
	ch := make(chan error, 1)
	go func() { ch <- tu.Wait() }()
	select {
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("Wait did not return")
		return nil
	}
}
