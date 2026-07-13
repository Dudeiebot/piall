package errors

import "errors"

var (
	ErrApiNotIntegrated   = errors.New("api not integrated")
	ErrSomethingWentWrong = errors.New("Something went wrong")
)
