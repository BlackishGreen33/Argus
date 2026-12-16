package cache

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"
)

type Cache struct {
	url, token, versionKey string
}

var cacheClient = &http.Client{
	Timeout: 750 * time.Millisecond,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func New() Cache {
	environment := os.Getenv("VERCEL_ENV")
	if environment == "" {
		environment = os.Getenv("NODE_ENV")
	}
	return Cache{
		url:        os.Getenv("UPSTASH_REDIS_REST_URL"),
		token:      os.Getenv("UPSTASH_REDIS_REST_TOKEN"),
		versionKey: "argus:go:" + environment + ":" + os.Getenv("DEMO_MODE") + ":cache:version",
	}
}

func (c Cache) enabled() bool {
	return c.url != "" && c.token != ""
}

func (c Cache) command(ctx context.Context, command ...any) (json.RawMessage, error) {
	payload, err := json.Marshal(command)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := cacheClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var result struct {
		Result json.RawMessage
		Error  string
	}
	if response.StatusCode != http.StatusOK ||
		json.NewDecoder(io.LimitReader(response.Body, 16<<20)).Decode(&result) != nil ||
		result.Error != "" || len(result.Result) == 0 {
		return nil, errors.New("Redis REST command failed")
	}
	return result.Result, nil
}

func Read[T any](ctx context.Context, cache Cache, key string, ttl int, load func() (T, error)) (T, error) {
	if !cache.enabled() {
		return load()
	}
	version, err := cache.command(ctx, "GET", cache.versionKey)
	if err != nil {
		return load()
	}
	cacheKey := cache.versionKey + ":" + string(version) + ":" + key
	value, err := cache.command(ctx, "GET", cacheKey)
	if err == nil {
		var payload string
		var decoded T
		if json.Unmarshal(value, &payload) == nil && json.Unmarshal([]byte(payload), &decoded) == nil {
			return decoded, nil
		}
	}
	data, err := load()
	if err == nil {
		if payload, marshalErr := json.Marshal(data); marshalErr == nil {
			cache.command(ctx, "SET", cacheKey, string(payload), "EX", ttl)
		}
	}
	return data, err
}

func (c Cache) Invalidate(ctx context.Context) {
	if c.enabled() {
		c.command(ctx, "INCR", c.versionKey)
	}
}
