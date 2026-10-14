package errors

import "errors"

type enhancedError struct {
	err        error
	additional []error
}

func Enhanced(err error) *enhancedError {
	return &enhancedError{
		err:        err,
		additional: []error{},
	}
}

func (e *enhancedError) Error() string {
	return e.err.Error()
}

func (e *enhancedError) WithUserMessage(msg string) *enhancedError {
	e.additional = append(e.additional, &userMessage{err: e.err, message: msg})
	return e
}

func (e *enhancedError) WithCategory(category ErrorCategory) *enhancedError {
	e.additional = append(e.additional, WithErrorCategory(e.err, category))
	return e
}

// Unwrap exposes the underlying error so errors.Is and errors.As see through the
// enhancement, matching the behaviour As already provides for the additional
// errors attached to it.
func (e *enhancedError) Unwrap() error {
	return e.err
}

// As finds what was added to the error before what it wraps, and what was
// added last first, so a message or category given when wrapping an error
// wins over the one the error already had.
//
// The added errors don't unwrap, so a search of one ends with it, and what
// this error wraps is searched once, last.
func (e *enhancedError) As(target any) bool {
	for i := len(e.additional) - 1; i >= 0; i-- {
		if errors.As(e.additional[i], target) {
			return true
		}
	}
	return errors.As(e.err, target)
}

// userMessage is a message added to an enhanced error. Unlike WithMessage it
// does not unwrap: the enhanced error already exposes what it wraps.
type userMessage struct {
	err     error
	message string
}

func (m *userMessage) Error() string {
	return m.err.Error()
}

func (m *userMessage) ErrorMessage() string {
	return m.message
}
