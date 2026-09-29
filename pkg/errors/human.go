package errors

type ErrorWithCode interface {
	error
	ErrorCode() string
}

type ErrorWithMessage interface {
	error
	ErrorMessage() string
}

type errorWithMessage struct {
	error
	message string
}

func WithMessage(err error, message string) ErrorWithMessage {
	return &errorWithMessage{
		error:   err,
		message: message,
	}
}

func (e *errorWithMessage) ErrorMessage() string {
	return e.message
}

// Unwrap exposes the wrapped error so errors.Is and errors.As see through the
// message. Without it, attaching a human-readable message would hide whatever
// the error actually is, which is the opposite of what wrapping is for.
func (e *errorWithMessage) Unwrap() error {
	return e.error
}
