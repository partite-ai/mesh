package errors

type ErrorCategory int

const (
	ErrorCategoryUnknown ErrorCategory = iota
	ErrorCategoryValidation
	ErrorCategoryConflict
	ErrorCategoryNotFound
)

type CategorizedError interface {
	error
	ErrorCategory() ErrorCategory
}

type categorizedError struct {
	err      error
	category ErrorCategory
}

func (e *categorizedError) Error() string {
	return e.err.Error()
}

func (e *categorizedError) ErrorCategory() ErrorCategory {
	return e.category
}

func WithErrorCategory(err error, category ErrorCategory) CategorizedError {
	return &categorizedError{
		err:      err,
		category: category,
	}
}
