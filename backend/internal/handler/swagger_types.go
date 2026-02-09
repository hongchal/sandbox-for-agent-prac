package handler

// ErrorResponse represents the standard error response format
// @Description Standard error response
type ErrorResponse struct {
	Error string `json:"error" example:"Resource not found"`
	Code  string `json:"code,omitempty" example:"NOT_FOUND"`
}
