package provider

import (
	"net/http"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go"
	"google.golang.org/genai"
)

// VendorStatusError carries the HTTP status of a vendor answer that a
// provider reads with net/http rather than an SDK. vendorStatuses reads it.
type VendorStatusError struct {
	StatusCode int
	Message    string
}

func (e *VendorStatusError) Error() string { return e.Message }

// vendorStatuses returns the HTTP status of every vendor answer in the error
// tree. The list is empty for an error with no status, such as a network
// error, a context error, or an error from code that is not an SDK. A
// provider that tries two routes joins both answers in one error. errors.As
// finds only the first match, so this function walks every branch. If you
// add a vendor SDK, add its error type here, or its rejections do not count.
func vendorStatuses(err error) []int {
	var codes []int
	var walk func(error)
	walk = func(err error) {
		switch e := err.(type) {
		case nil:
		case *anthropic.Error:
			codes = append(codes, e.StatusCode)
		case *openai.Error:
			codes = append(codes, e.StatusCode)
		case genai.APIError:
			// The SDK returns this error by value, not by pointer.
			codes = append(codes, e.Code)
		case *genai.APIError:
			codes = append(codes, e.Code)
		case *VendorStatusError:
			codes = append(codes, e.StatusCode)
		case interface{ Unwrap() []error }:
			for _, branch := range e.Unwrap() {
				walk(branch)
			}
		case interface{ Unwrap() error }:
			walk(e.Unwrap())
		}
	}
	walk(err)
	return codes
}

// isRejection reports whether a vendor error is an answer about the
// request: a 4xx other than 408 and 429. A joined error is a rejection
// when any one of its answers is.
func isRejection(err error) bool {
	for _, code := range vendorStatuses(err) {
		if code >= 400 && code < 500 &&
			code != http.StatusRequestTimeout &&
			code != http.StatusTooManyRequests {
			return true
		}
	}
	return false
}
