package httpapi

// APIError is the common error response shape for Cafe Contigo HTTP APIs.
type APIError struct {
	Error APIErrorBody `json:"error"`
}

type APIErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
