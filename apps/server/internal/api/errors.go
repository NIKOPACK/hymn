package api

import (
	"encoding/json"
	"errors"
	"net/http"
)

func writeAPIError(w http.ResponseWriter, status int, code ErrorCode, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Error{
		Code:    code,
		Message: message,
	})
}

// JSONRequestErrorHandler writes structured OpenAPI Error JSON when request binding fails.
func JSONRequestErrorHandler(w http.ResponseWriter, _ *http.Request, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeAPIError(w, http.StatusRequestEntityTooLarge, INVALIDARGUMENT, "request body too large")
		return
	}
	writeAPIError(w, http.StatusBadRequest, INVALIDARGUMENT, err.Error())
}

// JSONResponseErrorHandler writes structured OpenAPI Error JSON when response writing fails.
func JSONResponseErrorHandler(w http.ResponseWriter, _ *http.Request, _ error) {
	writeAPIError(w, http.StatusInternalServerError, SOURCEUNAVAILABLE, "internal server error")
}

// JSONStdErrorHandler writes structured OpenAPI Error JSON for path parameter binding errors.
func JSONStdErrorHandler(w http.ResponseWriter, _ *http.Request, err error) {
	writeAPIError(w, http.StatusBadRequest, INVALIDARGUMENT, err.Error())
}
