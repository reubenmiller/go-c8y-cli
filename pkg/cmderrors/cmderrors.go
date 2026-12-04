package cmderrors

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pkg/errors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iostreams"
	"github.com/tidwall/pretty"
)

const (
	// ErrTypeServer server error type. Server responded with an error
	ErrTypeServer = "serverError"

	// ErrTypeCommand command error. Local command error related to the usage of the tool etc.
	ErrTypeCommand = "commandError"

	// ErrTypeAssertion assertion error.
	ErrTypeAssertion = "assertionError"
)

// ErrHelp help error text. This error will not be displayed to the user
var ErrHelp = errors.New("help text: this is not an error")
var ErrAssertion = errors.New("assertion error")

type ExitCode int

const (
	ExitOK ExitCode = 0

	// Map HTTP status codes to exit codes
	ExitBadRequest400          ExitCode = 40
	ExitUnauthorized401        ExitCode = 1
	ExitForbidden403           ExitCode = 3
	ExitNotFound404            ExitCode = 4
	ExitMethodNotAllowed405    ExitCode = 5
	ExitConflict409            ExitCode = 9
	ExitExecutionTimeout413    ExitCode = 13
	ExitInvalidData422         ExitCode = 22
	ExitTooManyRequests429     ExitCode = 29
	ExitInternalServerError500 ExitCode = 50
	ExitNotImplemented501      ExitCode = 51
	ExitBadGateway502          ExitCode = 52
	ExitServiceUnavailable503  ExitCode = 53

	ExitGatewayTimeout504          ExitCode = 54
	ExitHTTPVersionNotSupported505 ExitCode = 55
	ExitVariantAlsoNegotiates506   ExitCode = 56
	ExitInsufficientStorage507     ExitCode = 57
	ExitLoopDetected508            ExitCode = 58

	ExitCancel              ExitCode = 2
	ExitUnknownError        ExitCode = 99
	ExitError               ExitCode = 100
	ExitUserError           ExitCode = 101
	ExitNoSession           ExitCode = 102
	ExitAbortedWithErrors   ExitCode = 103
	ExitCompletedWithErrors ExitCode = 104
	ExitJobLimitExceeded    ExitCode = 105
	ExitTimeout             ExitCode = 106
	ExitInvalidAlias        ExitCode = 107
	ExitDecryption          ExitCode = 108
	ExitAssertionError      ExitCode = 112

	// ExitInterrupted is the exit code of a process which was ended by Ctrl-C
	// (128 + SIGINT), as a shell reports it.
	ExitInterrupted ExitCode = 130
)

// CommandError is an error used to signal different error situations in command handling.
type CommandError struct {
	ErrorType       string `json:"errorType,omitempty"`
	Message         string `json:"message,omitempty"`
	silent          bool
	StatusCode      int                  `json:"statusCode,omitempty"`
	ExitCode        ExitCode             `json:"exitCode,omitempty"`
	URL             string               `json:"url,omitempty"`
	CumulocityError json.RawMessage      `json:"c8yResponse,omitempty"`
	Err             error                `json:"error,omitempty"`
	Processed       bool                 `json:"-"`
	WithRawMessage  bool                 `json:"-"`
	// OutputEmitted marks that the error body was already written to stdout as a
	// document by the command's output pipeline (the v2 --withError path), so the
	// post-command handler must not write it a second time.
	OutputEmitted bool                 `json:"-"`
	IO            *iostreams.IOStreams `json:"-"`
}

func (c CommandError) Unwrap() error {
	return c.Err
}

func (c CommandError) Error() string {
	return c.formatError(true)
}

func (c CommandError) ErrorPretty() string {
	return c.formatError(false)
}

func (c CommandError) formatError(disableRawMessage bool) string {
	details := ""
	if c.StatusCode > 0 {
		details = fmt.Sprintf(" ::StatusCode=%d", c.StatusCode)
	}
	if c.Err != nil {
		details = fmt.Sprintf("%s", c.Err)
	}
	message := strings.Builder{}
	if c.ErrorType != "" {
		message.WriteString(c.ErrorType + ":")
	}
	if c.Message != "" {
		message.WriteString(" " + c.Message)
	}
	if details != "" {
		message.WriteString(" " + details)
	}

	// Print raw response as microservices add additional information in the response
	if !disableRawMessage && c.WithRawMessage && len(c.CumulocityError) > 0 && c.IO != nil {
		message.WriteString(c.IO.ColorScheme().Red("\n\nError Response\n\n"))
		if json.Valid(c.CumulocityError) {
			b := pretty.PrettyOptions(c.CumulocityError, &pretty.Options{
				SortKeys: true,
				Width:    80,
				Prefix:   "",
				Indent:   "  ",
			})
			if c.IO.ColorEnabled() {
				b = pretty.Color(b, pretty.TerminalStyle)
			}
			message.Write(b)
		} else {
			message.Write(c.CumulocityError)
		}
	}

	return message.String()
}

func (c CommandError) ShortError() string {
	details := ""
	if c.StatusCode > 0 {
		details = fmt.Sprintf("statusCode=%d", c.StatusCode)
	}
	return strings.Join([]string{c.ErrorType + ":", details, c.Message}, " ")
}

// IsSilent returns true if the error should be silent
func (c CommandError) IsSilent() bool {
	return c.silent
}

// JSONString returns the json representation of the error
func (c CommandError) JSONString() string {
	out, err := json.Marshal(c)
	if err != nil {
		return fmt.Sprintf(`{"errorType":"%s", "message":"unexpected error. %s"}`, ErrTypeCommand, err)
	}
	return string(out)
}

type AssertionErrorContext string

var (
	ManagedObject          AssertionErrorContext = "managedObject"
	Tenant                 AssertionErrorContext = "tenant"
	ManagedObjectFragments AssertionErrorContext = "managedObjectFragments"
	AlarmCount             AssertionErrorContext = "alarmCount"
	EventCount             AssertionErrorContext = "eventCount"
	MeasurementCount       AssertionErrorContext = "measurementCount"
	OperationCount         AssertionErrorContext = "operationCount"
)

func NewSilentError() error {
	return CommandError{
		silent:   true,
		ExitCode: ExitError,
	}
}

// NewSilentErrorWithExitCode creates an error which is not logged, but sets the exit code.
// Used when the error has already been reported, e.g. by an external process
func NewSilentErrorWithExitCode(exitCode ExitCode, err error) CommandError {
	return CommandError{
		silent:   true,
		Err:      err,
		ExitCode: exitCode,
	}
}

// NewInterruptedError is the error of a command which Ctrl-C ended before it did
// its work (e.g. while a subscription connected). Like a process which the signal
// killed, it prints nothing and exits with code 130.
func NewInterruptedError() CommandError {
	return NewSilentErrorWithExitCode(ExitInterrupted, nil)
}

func NewAssertionError(e *AssertionError) error {
	return CommandError{
		silent:    false,
		Err:       e,
		ErrorType: ErrTypeAssertion,
		ExitCode:  ExitAssertionError,
	}
}

type AssertionError struct {
	Err     error                 `json:"err,omitempty"`
	Type    AssertionErrorContext `json:"type,omitempty"`
	Message string                `json:"message,omitempty"`
	Context interface{}           `json:"context,omitempty"`
	Wanted  interface{}           `json:"wanted,omitempty"`
	Got     interface{}           `json:"got,omitempty"`
}

func (e *AssertionError) Error() string {
	if e.Context != nil {
		return fmt.Sprintf("%s - wanted: %+v, got: %+v, context: %+v", e.Type, e.Wanted, e.Got, e.Context)
	}
	return fmt.Sprintf("%s - wanted: %+v, got: %+v", e.Type, e.Wanted, e.Got)
}

func (e *AssertionError) Unwrap() error {
	return ErrAssertion
	// return e.Err
}

// NewUserError creates a new user error
func NewUserError(a ...interface{}) CommandError {
	return CommandError{Message: fmt.Sprint(a...), ErrorType: ErrTypeCommand, ExitCode: ExitUserError, silent: false}
}

// NewUserErrorWithExitCode creates a user with a specific exit code
func NewUserErrorWithExitCode(exitCode ExitCode, a ...interface{}) CommandError {
	return CommandError{Message: fmt.Sprint(a...), ErrorType: ErrTypeCommand, ExitCode: exitCode, silent: false}
}

// NewUserErrorWithExitCode creates a user with a specific exit code
func NewErrorWithExitCode(exitCode ExitCode, err error, a ...interface{}) CommandError {
	return CommandError{Message: fmt.Sprint(a...), Err: err, ErrorType: ErrTypeCommand, ExitCode: exitCode, silent: false}
}

// NewSystemError creates a system error
func NewSystemError(a ...interface{}) CommandError {
	return CommandError{Message: fmt.Sprint(a...), ErrorType: ErrTypeCommand, ExitCode: ExitError, silent: false}
}

// NewAssertionError creates an assertion error
// func NewAssertionError(err error, a ...interface{}) CommandError {
// 	return CommandError{Message: fmt.Sprint(a...), err: err, ErrorType: ErrTypeAssertion, ExitCode: ExitAssertionError, silent: false}
// }

var httpStatusCodeToExitCode = map[int]ExitCode{
	400: ExitBadRequest400,
	401: ExitUnauthorized401,
	403: ExitForbidden403,
	404: ExitNotFound404,
	405: ExitMethodNotAllowed405,
	409: ExitConflict409,
	413: ExitExecutionTimeout413,
	422: ExitInvalidData422,
	429: ExitTooManyRequests429,
	500: ExitInternalServerError500,
	501: ExitNotImplemented501,
	502: ExitBadGateway502,
	503: ExitServiceUnavailable503,
	504: ExitGatewayTimeout504,
	505: ExitHTTPVersionNotSupported505,
	506: ExitVariantAlsoNegotiates506,
	507: ExitInsufficientStorage507,
	508: ExitLoopDetected508,
}

// ExitCodeFromStatusCode maps an HTTP status code to the corresponding CLI
// exit code, returning ExitUnknownError when the status is not specifically
// mapped. Exposed so callers that already hold the status (e.g. the v2
// streaming path, whose error type carries the code directly rather than a
// *c8y.Response) can build a CommandError with the right exit code.
func ExitCodeFromStatusCode(statusCode int) ExitCode {
	if v, ok := httpStatusCodeToExitCode[statusCode]; ok {
		return v
	}
	return ExitUnknownError
}

// NewSystemErrorF creates a custom system error
func NewSystemErrorF(format string, a ...interface{}) CommandError {
	return CommandError{Message: fmt.Sprintf(format, a...), ErrorType: ErrTypeCommand}
}

// NewErrorSummary create a error summary from a channel of errors
func NewErrorSummary(message string, errorsCh <-chan error) error {
	errorSummary := errors.New(message)
	hasError := false
	for err := range errorsCh {
		if err != nil {
			errorSummary = errors.WithStack(err)
			hasError = true
		}
	}
	if !hasError {
		return nil
	}
	return errorSummary
}
