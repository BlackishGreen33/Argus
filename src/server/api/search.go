package api

import (
	"net/http"
	"net/url"
	"strings"

	"argus/src/server/cache"
	"argus/src/server/httpjson"
	"argus/src/server/store"
)

type searchResult struct {
	Type     string `json:"type"`
	Label    string `json:"label"`
	Sublabel string `json:"sublabel"`
	Target   string `json:"target"`
}

type searchResponse struct {
	Data []searchResult `json:"data"`
}

func (a *publicAPI) search(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if query == "" {
		httpjson.Data(w, http.StatusOK, []searchResult{})
		return
	}
	ctx := r.Context()
	result, err := cache.Read(ctx, a.cache, "search:"+url.QueryEscape(query), 10, func() (searchResponse, error) {
		cves, err := a.store.ListCVEs(ctx, store.CVEFilters{Query: query, Page: 1, PageSize: 8})
		if err != nil {
			return searchResponse{}, err
		}
		components, err := a.store.ListComponents(ctx, query)
		if err != nil {
			return searchResponse{}, err
		}
		hits := make([]searchResult, 0, len(cves.Data)+min(len(components), 8))
		for _, item := range cves.Data {
			sublabel := ""
			if item.Title != nil {
				sublabel = *item.Title
			} else if item.Description != nil {
				sublabel = *item.Description
			}
			hits = append(hits, searchResult{
				Type: "CVE", Label: item.CVEID, Sublabel: sublabel, Target: item.CVEID,
			})
		}
		for _, item := range components[:min(len(components), 8)] {
			hits = append(hits, searchResult{Type: "Component", Label: item.Name, Sublabel: item.PURL, Target: item.PURL})
		}
		return searchResponse{Data: hits}, nil
	})
	if !operationError(w, r, err) {
		httpjson.Write(w, http.StatusOK, result)
	}
}
