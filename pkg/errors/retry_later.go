package errors

import (
	"math"
	"strconv"
	"time"
)

// A RetryLaterError refuses work until a later time. The API answers it with
// 429 Too Many Requests.
type RetryLaterError struct {
	// Code is a machine-readable reason, such as org_held.
	Code    string
	Message string
	RetryAt time.Time
}

func (e *RetryLaterError) Error() string {
	return e.Code + ": " + e.Message
}

func (e *RetryLaterError) ErrorMessage() string {
	return e.Message
}

// RetryAfter is the value of a Retry-After header for the error: the whole
// seconds until RetryAt, rounded up.
func (e *RetryLaterError) RetryAfter() string {
	seconds := int64(math.Ceil(time.Until(e.RetryAt).Seconds()))
	return strconv.FormatInt(max(seconds, 0), 10)
}
