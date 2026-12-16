package backend

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed demo.json
var demoJSON []byte

//go:embed openapi.json
var openAPI []byte

type publicAPI struct {
	store *store
	auth  *authService
	cache readCache
}

// Handler creates the public API of one Next.js Go process.
func Handler() http.Handler {
	initialize := sync.OnceValues(func() (http.Handler, error) {
		s, err := openStore()
		if err != nil {
			slog.Error("Argus store initialization failed", "error", err)
			return nil, err
		}
		return (&publicAPI{store: s, auth: newAuthService(), cache: newReadCache()}).routes(), nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		api, err := initialize()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "数据服务暂时不可用")
			return
		}
		api.ServeHTTP(w, r)
	})
}

func openStore() (*store, error) {
	s := &store{}
	if os.Getenv("DEMO_MODE") == "false" {
		pool, err := openDatabase(context.Background())
		if err != nil {
			return nil, err
		}
		s.db = pool
	} else if err := json.Unmarshal(demoJSON, &s.demo); err != nil {
		return nil, err
	}
	return s, nil
}

func openDatabase(ctx context.Context) (*pgxpool.Pool, error) {
	config, err := databaseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return nil, err
	}
	return pgxpool.NewWithConfig(ctx, config)
}

func databaseConfig(raw string) (*pgxpool.Config, error) {
	dsn, err := url.Parse(raw)
	if err != nil || (dsn.Scheme != "postgresql" && dsn.Scheme != "postgres") {
		return nil, errors.New("DATABASE_URL must be a PostgreSQL URL")
	}
	params := dsn.Query()
	// Prisma's compatibility option is not a PostgreSQL connection parameter.
	params.Del("pgbouncer")
	dsn.RawQuery = params.Encode()
	config, err := pgxpool.ParseConfig(dsn.String())
	if err != nil {
		return nil, errors.New("invalid DATABASE_URL")
	}
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	config.MaxConns = 5
	return config, nil
}

func (a *publicAPI) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "argus", "backend": "go", "go": runtime.Version()})
	})
	mux.HandleFunc("GET /api/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(openAPI)
	})
	mux.HandleFunc("GET /api/docs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><html><head><meta charset="utf-8"><title>Argus REST API</title></head><body style="font-family:system-ui;padding:40px;background:#f4f1eb;color:#262522"><h1>Argus REST API</h1><p>OpenAPI JSON: <a href="/api/openapi.json">/api/openapi.json</a></p><p>Try <code>GET /api/cves</code> or <code>GET /api/overview</code>.</p></body></html>`)
	})
	a.auth.registerAuth(mux)
	a.registerResources(mux)
	a.registerImports(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "接口不存在")
	})
	return mux
}

func (a *publicAPI) admin(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, ok := a.auth.requireAdmin(w, r)
	if !ok {
		writeError(w, http.StatusForbidden, "Admin login required")
	}
	return actor, ok
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	var raw json.RawMessage
	return decoder.Decode(&raw) == nil && len(raw) != 0 && raw[0] == '{' &&
		decoder.Decode(new(any)) == io.EOF && json.Unmarshal(raw, target) == nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("write response", "error", err)
	}
}

func writeData(w http.ResponseWriter, status int, value any) {
	writeJSON(w, status, map[string]any{"data": value})
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": map[string]string{"message": message}})
}

func operationError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, errInvalidMutation):
		writeError(w, http.StatusBadRequest, "请求字段无效")
	case errors.Is(err, errConflict):
		writeError(w, http.StatusConflict, "Component already exists")
	default:
		slog.Error("API operation failed", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "服务器处理请求失败")
	}
	return true
}
