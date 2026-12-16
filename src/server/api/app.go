package api

import (
	"errors"
	"log/slog"
	"net/http"
	"sync"

	"argus/src/server/auth"
	"argus/src/server/cache"
	"argus/src/server/httpjson"
	"argus/src/server/store"
)

type publicAPI struct {
	store *store.Store
	auth  *auth.Service
	cache cache.Cache
}

// Handler creates the public API of one Next.js Go process.
func Handler() http.Handler {
	initialize := sync.OnceValues(func() (http.Handler, error) {
		s, err := store.Open()
		if err != nil {
			slog.Error("Argus store initialization failed", "error", err)
			return nil, err
		}
		return (&publicAPI{store: s, auth: auth.New(), cache: cache.New()}).routes(), nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		api, err := initialize()
		if err != nil {
			httpjson.Error(w, http.StatusServiceUnavailable, "数据服务暂时不可用")
			return
		}
		api.ServeHTTP(w, r)
	})
}

func (a *publicAPI) routes() http.Handler {
	mux := http.NewServeMux()
	a.registerSystem(mux)
	a.auth.Register(mux)
	a.registerCVEs(mux)
	a.registerComponents(mux)
	a.registerImports(mux)
	mux.HandleFunc("GET /api/search", a.search)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpjson.Error(w, http.StatusNotFound, "接口不存在")
	})
	return mux
}

func (a *publicAPI) admin(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, ok := a.auth.RequireAdmin(w, r)
	if !ok {
		httpjson.Error(w, http.StatusForbidden, "Admin login required")
	}
	return actor, ok
}

func operationError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrInvalidMutation):
		httpjson.Error(w, http.StatusBadRequest, "请求字段无效")
	case errors.Is(err, store.ErrConflict):
		httpjson.Error(w, http.StatusConflict, "Component already exists")
	default:
		slog.Error("API operation failed", "method", r.Method, "path", r.URL.Path, "error", err)
		httpjson.Error(w, http.StatusInternalServerError, "服务器处理请求失败")
	}
	return true
}
