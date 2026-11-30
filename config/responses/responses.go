// Package responses writes the gateway's JSON replies.
package responses

import (
	"encoding/json"
	"net/http"
)

// JSON writes body as JSON with the given status.
func JSON(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// Error writes {"error": message} with the given status.
func Error(w http.ResponseWriter, status int, message string) {
	JSON(w, status, map[string]any{"error": message})
}
