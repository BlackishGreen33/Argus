package httpjson

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
)

func Read(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	var raw json.RawMessage
	return decoder.Decode(&raw) == nil && len(raw) != 0 && raw[0] == '{' &&
		decoder.Decode(new(any)) == io.EOF && json.Unmarshal(raw, target) == nil
}

func Write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("write response", "error", err)
	}
}

func Data(w http.ResponseWriter, status int, value any) {
	Write(w, status, map[string]any{"data": value})
}

func Error(w http.ResponseWriter, status int, message string) {
	Write(w, status, map[string]any{"ok": false, "error": map[string]string{"message": message}})
}
