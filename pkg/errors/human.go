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
