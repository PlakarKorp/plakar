package reporting

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/snapshot/header"
	"github.com/stretchr/testify/require"
)

// recordingEmitter records every report it is asked to emit.
type recordingEmitter struct {
	mu    sync.Mutex
	names []string
}

func (e *recordingEmitter) Emit(_ context.Context, r *Report) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.names = append(e.names, r.Task.Name)
	return nil
}

func (e *recordingEmitter) emitted() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.names...)
}

// withRecorder pins a recording emitter on the reporter so getEmitter does not
// try to reach the network. It must be called before any report is published.
func withRecorder(r *Reporter) *recordingEmitter {
	rec := &recordingEmitter{}
	r.emitter = rec
	r.emitter_timeout = time.Now().Add(time.Hour)
	return rec
}

func TestStopAndWaitDrainsAllPublishedReports(t *testing.T) {
	r := NewReporter(newCtx(t))
	rec := withRecorder(r)

	for _, name := range []string{"a", "b", "c"} {
		rp := r.NewReport()
		rp.TaskStart("backup", name)
		rp.TaskDone()
	}
	r.StopAndWait()

	require.ElementsMatch(t, []string{"a", "b", "c"}, rec.emitted(),
		"every published report must be emitted before StopAndWait returns")
}

func TestStopAndWaitSkipsIgnoredReports(t *testing.T) {
	r := NewReporter(newCtx(t))
	rec := withRecorder(r)

	ignored := r.NewReport()
	ignored.SetIgnore()
	ignored.TaskStart("", "ignored")
	ignored.TaskDone()

	kept := r.NewReport()
	kept.TaskStart("check", "kept")
	kept.TaskDone()

	r.StopAndWait()
	require.Equal(t, []string{"kept"}, rec.emitted())
}

func TestReporterExitsOnContextCancelAfterDraining(t *testing.T) {
	ctx := newCtx(t)
	r := NewReporter(ctx)
	rec := withRecorder(r)

	rp := r.NewReport()
	ctx.Cancel(nil)

	// The reporter is waiting for the outstanding report before it exits.
	select {
	case <-r.done:
		t.Fatal("reporter exited before the outstanding report was published")
	case <-time.After(50 * time.Millisecond):
	}

	rp.TaskStart("backup", "late")
	rp.TaskDone()

	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		t.Fatal("reporter did not exit after the context was cancelled")
	}
	require.Equal(t, []string{"late"}, rec.emitted())

	// StopAndWait remains safe once the goroutine is gone.
	r.StopAndWait()
}

func TestTaskWarningFormatsMessage(t *testing.T) {
	r := NewReporter(newCtx(t))
	withRecorder(r)
	defer r.StopAndWait()

	rp := r.NewReport()
	rp.TaskStart("backup", "n")
	rp.TaskWarning("warning: %d files skipped", 3)
	require.Equal(t, StatusWarning, rp.Task.Status)
	require.Equal(t, TaskErrorCode(0), rp.Task.ErrorCode)
	require.Equal(t, "warning: 3 files skipped", rp.Task.ErrorMessage)
	require.False(t, rp.Timestamp.IsZero(), "Publish must stamp the report")
}

func TestHttpEmitterEmitEncodeError(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()

	report := &Report{Snapshot: &ReportSnapshot{Header: header.Header{
		Classifications: []header.Classification{{
			Classes: []header.Class{{Name: "x", Probability: math.NaN()}},
		}},
	}}}

	err := (&HttpEmitter{url: srv.URL}).Emit(context.Background(), report)
	require.ErrorContains(t, err, "failed to encode report")
	require.Zero(t, hits.Load(), "nothing must be sent when encoding fails")
}

func TestGetEmitterServiceStatusErrorFallsBackToNull(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	t.Setenv("PLAKAR_API_URL", srv.URL)

	ctx := newCtx(t)
	require.NoError(t, ctx.GetCookies().PutAuthToken("tok"))
	r := NewReporter(ctx)
	defer r.StopAndWait()

	em := r.getEmitter()
	_, ok := em.(*NullEmitter)
	require.True(t, ok, "a failing alerting status check must not enable reporting, got %T", em)
	require.NotZero(t, hits.Load(), "the alerting status must have been queried")
}

func TestReportsPostedToReportingEndpointUnderAPIOverride(t *testing.T) {
	var reportPaths []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/account/services/alerting" {
			_, _ = w.Write([]byte(`{"enabled":true}`))
			return
		}
		if r.Method == http.MethodPost {
			mu.Lock()
			reportPaths = append(reportPaths, r.URL.Path)
			mu.Unlock()
		}
	}))
	defer srv.Close()
	t.Setenv("PLAKAR_API_URL", srv.URL)

	ctx := newCtx(t)
	require.NoError(t, ctx.GetCookies().PutAuthToken("tok"))
	r := NewReporter(ctx)
	rp := r.NewReport()
	rp.TaskStart("backup", "nightly")
	rp.TaskDone()
	r.StopAndWait()

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{"/v1/reporting/reports"}, reportPaths)
}
