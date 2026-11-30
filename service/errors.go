package service

import "fmt"

// Errors come in two kinds, and the language follows the audience:
//
//	RuleError   the request is well formed, but the game situation breaks the
//	            rules (wrong turn, wrong hand size, ...). Player facing, so the
//	            message is Hungarian. HTTP 422.
//	InputError  the request itself is malformed or incomplete (bad codes,
//	            out-of-range values, missing parameters). Developer facing,
//	            so the message is English. HTTP 400.
//
// Anything else is an internal failure (English, HTTP 500).

// RuleError: the described game situation breaks the rules.
type RuleError struct{ Msg string }

func (e *RuleError) Error() string { return e.Msg }

// RuleErrorf builds a RuleError (Hungarian message).
func RuleErrorf(format string, a ...any) error {
	return &RuleError{Msg: fmt.Sprintf(format, a...)}
}

// InputError: the caller's input is malformed or incomplete.
type InputError struct{ Msg string }

func (e *InputError) Error() string { return e.Msg }

// InputErrorf builds an InputError (English message).
func InputErrorf(format string, a ...any) error {
	return &InputError{Msg: fmt.Sprintf(format, a...)}
}
