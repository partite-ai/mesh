package provider

import (
	"errors"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go"
	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// HTTPStatusError carries the HTTP status of an API answer that a provider
// reads with net/http, or with an SDK that httpStatus does not know.
// httpStatus reads it.
type HTTPStatusError struct {
	StatusCode int
	Message    string
}

func (e *HTTPStatusError) Error() string { return e.Message }

// httpStatus returns the HTTP status of the API answer in the error, if the
// error carries one. A network error, a context error, or an error from code
// that is not an SDK carries none. The status can sit under a wrap, or under
// a join of two answers as in the Fireworks listing, so the function walks
// the error tree and returns the first status it finds. If you add a
// provider SDK, add its error type here, or its rejections do not count.
func httpStatus(err error) (int, bool) {
	switch e := err.(type) {
	case *anthropic.Error:
		return e.StatusCode, true
	case *openai.Error:
		return e.StatusCode, true
	case genai.APIError:
		// The SDK returns this error by value, not by pointer.
		return e.Code, true
	case *genai.APIError:
		return e.Code, true
	case *HTTPStatusError:
		return e.StatusCode, true
	case interface{ Unwrap() []error }:
		for _, branch := range e.Unwrap() {
			if code, ok := httpStatus(branch); ok {
				return code, true
			}
		}
	case interface{ Unwrap() error }:
		return httpStatus(e.Unwrap())
	}
	return 0, false
}

// isRejection reports whether an API error is an answer about the
// request: a 4xx other than 408 and 429. An error that joins two answers is
// classified by the first status in it. A transient model.ModelError is not a
// rejection, also with a 4xx status.
func isRejection(err error) bool {
	var modelErr model.ModelError
	if errors.As(err, &modelErr) && modelErr.IsTransient() {
		return false
	}
	code, ok := httpStatus(err)
	return ok && code >= 400 && code < 500 &&
		code != http.StatusRequestTimeout &&
		code != http.StatusTooManyRequests
}
