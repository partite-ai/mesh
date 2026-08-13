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
	e.additional = append(e.additional, WithMessage(e.err, msg))
	return e
}

func (e *enhancedError) WithCategory(category ErrorCategory) *enhancedError {
	e.additional = append(e.additional, WithErrorCategory(e.err, category))
	return e
}

func (e *enhancedError) As(target any) bool {
	if errors.As(e.err, target) {
		return true
	}
	for _, additionalErr := range e.additional {
		if errors.As(additionalErr, target) {
			return true
		}
	}
	return false
}
