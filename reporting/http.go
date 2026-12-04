package reporting

import (
	"bytes"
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

func SendReportEntries(ctx *appcontext.AppContext, reports []*DBReport) error {
	// Check if user is logged
	token, _ := ctx.GetCookies().GetAuthToken()
	if token == "" {
		return nil
	}

	// Is alerting enabled
	sc := services.NewServiceConnector(ctx, token)
	enabled, err := sc.GetServiceStatus("alerting")
	if err != nil {
		ctx.GetLogger().Warn("failed to check alerting service: %v", err)
		return nil
	}
	if !enabled {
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
		return fmt.Errorf("failed to encode report: %s", err)
	}

	var payload []byte
	if payload, err = json.Marshal(jar); err != nil {
		return fmt.Errorf("failed to encode report: %s", err)
	}

	url := os.Getenv("PLAKAR_API_URL")
	if url == "" {
		url = PLAKAR_API_URL
	}
	url += "/v1/journal/store"
	req, err := http.NewRequest("POST", url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", fmt.Sprintf("plakar/%s (%s/%s)", utils.VERSION, runtime.GOOS, runtime.GOARCH))
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))
	req.Header.Set("Content-Type", "application/json")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if 200 <= res.StatusCode && res.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("request failed with status %s", res.Status)
}
