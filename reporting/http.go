package reporting

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/services"
	"github.com/PlakarKorp/plakar/utils"
)

const PLAKAR_API_URL = "https://api.plakar.io"
const BATCH_SIZE = 20

type JournalEntry struct {
	Type      string    `json:"type"`
	Version   string    `json:"version"`
	Payload   []byte    `json:"payload"`
	Timestamp time.Time `json:"timestamp"`
}

type JournalAddRequest struct {
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}

var httpClient = http.Client{
	Timeout: 10 * time.Second,
}

func (s *Store) SendReportEntries(ctx context.Context, appCtx *appcontext.AppContext) error {
	// Since checking the alerting status involves a network call, it's cheaper
	// to first check if we have anything to send.
	reports, err := s.GetUnsentReports(BATCH_SIZE)
	if err != nil {
		return fmt.Errorf("failed to fetch unsent reports: %w", err)
	}

	if len(reports) == 0 {
		return nil
	}

	// Check if user is logged
	token, _ := appCtx.GetCookies().GetAuthToken()
	if token == "" {
		return nil
	}

	// Is alerting enabled
	sc := services.NewServiceConnector(appCtx, token)
	enabled, err := sc.GetServiceStatus("alerting")
	if err != nil {
		appCtx.GetLogger().Warn("failed to check alerting service: %v", err)
		return nil
	}
	if !enabled {
		return nil
	}

	batchSize := BATCH_SIZE
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		reports, err := s.GetUnsentReports(batchSize)
		if err != nil {
			return fmt.Errorf("failed to fetch unsent reports: %w", err)
		}
		if len(reports) == 0 {
			return nil
		}

		var entriesPayload []JournalEntry
		for i := range reports {
			entriesPayload = append(entriesPayload, JournalEntry{
				Type:      reports[i].Type,
				Version:   "v1.0.0",
				Payload:   reports[i].Payload,
				Timestamp: reports[i].Timestamp,
			})
		}

		var jar JournalAddRequest
		if jar.Payload, err = json.Marshal(entriesPayload); err != nil {
			return fmt.Errorf("failed to encode report: %w", err)
		}

		var payload []byte
		if payload, err = json.Marshal(jar); err != nil {
			return fmt.Errorf("failed to encode report: %w", err)
		}

		url := os.Getenv("PLAKAR_API_URL")
		if url == "" {
			url = PLAKAR_API_URL
		}
		url += "/api/v1/journal/store"
		req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("failed to create http req: %w", err)
		}
		req.Header.Set("User-Agent", fmt.Sprintf("plakar/%s (%s/%s)", utils.VERSION, runtime.GOOS, runtime.GOARCH))
		req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))
		req.Header.Set("Content-Type", "application/json")

		res, err := httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("failed to send reports: %w", err)
		}
		res.Body.Close()

		if res.StatusCode < 200 || res.StatusCode >= 300 {
			if res.StatusCode == http.StatusRequestEntityTooLarge && batchSize > 1 {
				batchSize = max(1, 2*batchSize/3)
				continue
			}
			return fmt.Errorf("request failed with status %s", res.Status)
		}

		// Alright, we sent them it's now safe to mark as sent
		if err := s.markAsSent(reports); err != nil {
			return fmt.Errorf("failed to mark reports as sent: %w", err)
		}

		if len(reports) < batchSize {
			// last batch we can stop
			return nil
		}
	}
}
