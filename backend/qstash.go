package backend

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type importQueue struct {
	url     string
	token   string
	worker  string
	current []byte
	next    []byte
}

func loadImportQueue() importQueue {
	trimEnv := func(key string) string { return strings.TrimSpace(os.Getenv(key)) }
	queue := importQueue{
		token: trimEnv("QSTASH_TOKEN"), current: []byte(trimEnv("QSTASH_CURRENT_SIGNING_KEY")),
		next: []byte(trimEnv("QSTASH_NEXT_SIGNING_KEY")),
	}
	if endpoint := parseQueueURL(trimEnv("QSTASH_URL")); endpoint != nil && endpoint.RawQuery == "" && !endpoint.ForceQuery {
		queue.url = strings.TrimRight(endpoint.String(), "/")
	}
	if worker := parseQueueURL(trimEnv("IMPORT_WORKER_URL")); worker != nil && worker.EscapedPath() == importWorkerPath {
		queue.worker = worker.String()
	}
	return queue
}

func parseQueueURL(value string) *url.URL {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.User != nil || parsed.Fragment != "" {
		return nil
	}
	return parsed
}

func (q importQueue) verifiesSignatures() bool {
	return len(q.current) != 0 && len(q.next) != 0
}

var queueHTTPClient = &http.Client{
	Timeout: 5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (q importQueue) publish(ctx context.Context, id, actor string) bool {
	if q.url == "" || q.token == "" || q.worker == "" || !q.verifiesSignatures() {
		return false
	}
	body, err := json.Marshal(map[string]string{"jobId": id, "actorEmail": actor})
	if err != nil {
		return false
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, q.url+"/v2/publish/"+q.worker, bytes.NewReader(body))
	if err != nil {
		return false
	}
	request.Header.Set("Authorization", "Bearer "+q.token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Upstash-Retries", "3")
	response, err := queueHTTPClient.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode >= 200 && response.StatusCode < 300
}

func (q importQueue) verify(signature string, body []byte, target string) bool {
	if !q.verifiesSignatures() || target == "" || len(signature) > 4096 {
		return false
	}
	head, rest, ok := strings.Cut(signature, ".")
	if !ok {
		return false
	}
	payload, tag, ok := strings.Cut(rest, ".")
	if !ok {
		return false
	}
	encoding := base64.RawURLEncoding.Strict()
	digest, err := encoding.DecodeString(tag)
	if err != nil || len(digest) != sha256.Size {
		return false
	}
	signed := []byte(signature[:len(head)+len(payload)+1])
	matches := func(key []byte) bool {
		mac := hmac.New(sha256.New, key)
		mac.Write(signed)
		return hmac.Equal(digest, mac.Sum(nil))
	}
	if !matches(q.current) && !matches(q.next) {
		return false
	}

	var header struct {
		Algorithm string   `json:"alg"`
		Critical  []string `json:"crit"`
	}
	rawHeader, err := encoding.DecodeString(head)
	if err != nil || json.Unmarshal(rawHeader, &header) != nil || header.Algorithm != "HS256" || len(header.Critical) != 0 {
		return false
	}
	var claims struct {
		Issuer    string  `json:"iss"`
		Subject   string  `json:"sub"`
		Body      string  `json:"body"`
		Expires   float64 `json:"exp"`
		NotBefore float64 `json:"nbf"`
	}
	rawPayload, err := encoding.DecodeString(payload)
	if err != nil || json.Unmarshal(rawPayload, &claims) != nil {
		return false
	}
	now := float64(time.Now().Unix())
	if claims.Issuer != "Upstash" || claims.Subject != target || now >= claims.Expires || now < claims.NotBefore {
		return false
	}
	bodyHash := sha256.Sum256(body)
	return strings.TrimRight(claims.Body, "=") == encoding.EncodeToString(bodyHash[:])
}
