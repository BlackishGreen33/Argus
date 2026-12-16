package backend

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestImportWorkerAuthenticatesAndPrepares(t *testing.T) {
	const target = "https://argus.example/api/import-worker"
	const currentKey = "test-current-key"
	const nextKey = "test-next-key"
	t.Setenv("QSTASH_CURRENT_SIGNING_KEY", currentKey)
	t.Setenv("QSTASH_NEXT_SIGNING_KEY", nextKey)

	s := &store{}
	job, err := s.createImportJob(context.Background(), actorRequest{ActorEmail: "admin@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	a := &publicAPI{store: s, auth: &authService{adminEmail: "admin@example.com"}}
	mux := http.NewServeMux()
	a.registerImports(mux)

	body := "{\n \"jobId\": \"" + job.ID + "\"\n}"
	now := time.Now().Unix()
	currentSignature := testWorkerSignature(body, target, currentKey, now-10, now+300)
	nextSignature := testWorkerSignature(body, target, nextKey, now-10, now+300)
	check := func(t *testing.T, url, signature, data string, want int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, url, strings.NewReader(data))
		if signature != "" {
			request.Header.Set("Upstash-Signature", signature)
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("worker returned %d, want %d: %s", response.Code, want, response.Body.String())
		}
		return response
	}

	for _, input := range []struct {
		name, url, signature, data string
	}{
		{"missing", target, "", body},
		{"changed-body", target, currentSignature, body + "\n"},
		{"changed-url", target + "?other=1", currentSignature, body},
		{"expired", target, testWorkerSignature(body, target, currentKey, now-300, now-1), body},
		{"not-yet-valid", target, testWorkerSignature(body, target, currentKey, now+100, now+300), body},
	} {
		t.Run(input.name, func(t *testing.T) {
			check(t, input.url, input.signature, input.data, http.StatusUnauthorized)
		})
	}
	for _, signature := range []string{currentSignature, nextSignature} {
		response := check(t, target, signature, body, http.StatusOK)
		var result struct {
			Data importJob
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil ||
			result.Data.Status != "PREVIEW_READY" || result.Data.Summary["candidates"] != 3576 {
			t.Fatalf("unexpected worker preview: %s (%v)", response.Body.String(), err)
		}
	}
	if len(s.demo.Audit) != 2 || s.demo.Audit[0].Action != "IMPORT_PREVIEW_READY" {
		t.Fatalf("duplicate worker delivery wrote an extra audit event: %+v", s.demo.Audit)
	}

	t.Setenv("QSTASH_NEXT_SIGNING_KEY", "")
	mux = http.NewServeMux()
	a.registerImports(mux)
	check(t, target, currentSignature, body, http.StatusServiceUnavailable)
}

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

	queue := loadImportQueue()
	if !queue.publish(context.Background(), "job-id", "admin@example.com") {
		t.Fatal("publish rejected a successful response")
	}
	status = http.StatusServiceUnavailable
	if queue.publish(context.Background(), "job-id", "admin@example.com") {
		t.Fatal("failed publish prevented the synchronous fallback")
	}
}

type queueTestTransport func(*http.Request) (*http.Response, error)

func (f queueTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func testWorkerSignature(body, target, key string, notBefore, expiry int64) string {
	hash := sha256.Sum256([]byte(body))
	payload, _ := json.Marshal(map[string]any{
		"iss": "Upstash", "sub": target, "exp": expiry, "nbf": notBefore,
		"body": base64.URLEncoding.EncodeToString(hash[:]),
	})
	encode := base64.RawURLEncoding.EncodeToString
	data := encode([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + encode(payload)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(data))
	return data + "." + encode(mac.Sum(nil))
}
