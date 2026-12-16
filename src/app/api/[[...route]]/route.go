package route

import (
	"net/http"

	"argus/backend"
)

var api = backend.Handler()

func GET(w http.ResponseWriter, r *http.Request) {
	api.ServeHTTP(w, r)
}

func POST(w http.ResponseWriter, r *http.Request) {
	api.ServeHTTP(w, r)
}

func PATCH(w http.ResponseWriter, r *http.Request) {
	api.ServeHTTP(w, r)
}

func DELETE(w http.ResponseWriter, r *http.Request) {
	api.ServeHTTP(w, r)
}
