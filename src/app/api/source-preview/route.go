package route

import (
	"encoding/json"
	"net/http"
	"sync"

	"argus/backend/source"
)

var loadSource = sync.OnceValues(source.Load)

func GET(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	data, err := loadSource()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": map[string]string{"message": "无法读取内建来源"},
		})
		return
	}
	w.Header().Set("X-Argus-Backend", "next-route-go")
	json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]int{"cves": len(data.CVEs), "components": len(data.Components)},
	})
}
