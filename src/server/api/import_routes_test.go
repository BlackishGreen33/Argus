package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"argus/src/server/auth"
	"argus/src/server/store"
)

func TestImportWorkerAuthenticatesAndPrepares(t *testing.T) {
	const target = "https://argus.example/api/import-worker"
	const currentKey = "test-current-key"
	const nextKey = "test-next-key"
	t.Setenv("DEMO_MODE", "false")
	t.Setenv("ADMIN_EMAIL", "admin@example.com")
	t.Setenv("QSTASH_CURRENT_SIGNING_KEY", currentKey)
	t.Setenv("QSTASH_NEXT_SIGNING_KEY", nextKey)

	s := &store.Store{}
	job, err := s.CreateImportJob(context.Background(), "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	a := &publicAPI{store: s, auth: auth.New()}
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
			Data store.ImportJob
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil ||
			result.Data.Status != "PREVIEW_READY" || result.Data.Summary["candidates"] != 3576 {
			t.Fatalf("unexpected worker preview: %s (%v)", response.Body.String(), err)
		}
	}
	events, err := s.ListAuditEvents(context.Background())
	if err != nil || len(events) != 2 || events[0].Action != "IMPORT_PREVIEW_READY" {
		t.Fatalf("duplicate worker delivery changed audit events: %+v (%v)", events, err)
	}

	t.Setenv("QSTASH_NEXT_SIGNING_KEY", "")
	mux = http.NewServeMux()
	a.registerImports(mux)
	check(t, target, currentSignature, body, http.StatusServiceUnavailable)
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
