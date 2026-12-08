package server

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// apiError follows the error format of the Pterodactyl APIs, so existing
// API clients keep parsing errors the same way:
//
//	{"errors":[{"code":"NotFoundHttpException","status":"404","detail":"..."}]}
type apiError struct {
	Code   string `json:"code"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, map[string][]apiError{
		"errors": {{Code: code, Status: strconv.Itoa(status), Detail: detail}},
	})
}
