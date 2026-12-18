package main

import (
	"encoding/json"
	"net/http"

	"nas-panel/common"
)

// modulesAPIResponse is the authenticated GET /api/modules response shape.
type modulesAPIResponse struct {
	Edition string              `json:"edition"`
	Modules []common.ModuleInfo `json:"modules"`
}

// handleModulesAPI returns the modules visible in the current edition.
func handleModulesAPI(reg *common.Registry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		edition := common.CurrentEdition()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(modulesAPIResponse{
			Edition: string(edition),
			Modules: reg.ModuleInfos(string(edition)),
		})
	}
}
