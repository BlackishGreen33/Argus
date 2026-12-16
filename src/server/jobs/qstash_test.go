package jobs

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestImportQueuePublishesWithDeliveryRetries(t *testing.T) {
	t.Setenv("QSTASH_URL", "https://qstash.example/")
	t.Setenv("QSTASH_TOKEN", "test-publish-token")
	t.Setenv("QSTASH_CURRENT_SIGNING_KEY", "test-current-key")
	t.Setenv("QSTASH_NEXT_SIGNING_KEY", "test-next-key")
	t.Setenv("IMPORT_WORKER_URL", "https://argus.example/api/import-worker")

	previous := queueHTTPClient
	t.Cleanup(func() { queueHTTPClient = previous })
	status := http.StatusCreated
	queueHTTPClient = &http.Client{Transport: queueTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://qstash.example/v2/publish/https://argus.example/api/import-worker" ||
			r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer test-publish-token" ||
			r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Upstash-Retries") != "3" {
			t.Fatalf("unexpected QStash request %s %s", r.Method, r.URL)
		}
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["jobId"] != "job-id" ||
			payload["actorEmail"] != "admin@example.com" {
			t.Fatalf("unexpected request body: %+v (%v)", payload, err)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}

	queue := Load()
	if !queue.Publish(context.Background(), "job-id", "admin@example.com") {
		t.Fatal("publish rejected a successful response")
	}
	status = http.StatusServiceUnavailable
	if queue.Publish(context.Background(), "job-id", "admin@example.com") {
		t.Fatal("failed publish prevented the synchronous fallback")
	}
}

type queueTestTransport func(*http.Request) (*http.Response, error)

func (f queueTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
