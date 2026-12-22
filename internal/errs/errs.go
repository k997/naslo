// Package errs 是产品错误模型：typed 错误、稳定的 wire 错误码、固定
// HTTP 状态映射与重试分类。只读无权、未知观察、版本冲突、不支持、结果
// 不明分别表达（architecture.md §12）；未分类码默认 TERMINAL，未知码
// 映射 500，启动期 Validate 保证新增码必有 status 映射。
package errs

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
)

// Code is a stable, wire-visible error identifier. Codes are part of the API
// contract: the JSON error body is {"error":{"code","message","details"}} and
// every code maps to a fixed HTTP status — the mapping must not drift per
// call site.
type Code string

// RetryClass projects an error onto the retry vocabulary: RETRY_READ
// (transient — back off and retry), REPLAN (target/authorization changed —
// never auto-retry under the old confirmation), BLOCKED (insufficiency that
// will not heal by waiting alone), UNCERTAIN (side effect or commit unknown —
// never start a second effect) and TERMINAL (decided failure). Everything not
// classified explicitly is TERMINAL so an unclassified code can never invite
// an unsafe automatic retry.
type RetryClass string

const (
	RetryRead RetryClass = "RETRY_READ"
	Replan    RetryClass = "REPLAN"
	Blocked   RetryClass = "BLOCKED"
	Uncertain RetryClass = "UNCERTAIN"
	Terminal  RetryClass = "TERMINAL"
)

// The trimmed naslo wire vocabulary (architecture.md §12: the five
// distinguished expressions plus the shared infra codes). Domain packages and
// facility packages alike extend it with Declare/Define from init — never by
// typing a bare Code at a call site (internal/sqlite's RECOVERY_REQUIRED is
// the working example).
const (
	CodeVersionConflict        Code = "RESOURCE_VERSION_CONFLICT"
	CodeDependencyBlocked      Code = "DEPENDENCY_BLOCKED"
	CodeAlreadyExists          Code = "ALREADY_EXISTS"
	CodeOperationInProgress    Code = "OPERATION_IN_PROGRESS"
	CodeNotFound               Code = "NOT_FOUND"
	CodePermissionDenied       Code = "PERMISSION_DENIED"
	CodeSchemaInvalid          Code = "SCHEMA_INVALID"
	CodeUnsupported            Code = "UNSUPPORTED"
	CodeNotImplemented         Code = "NOT_IMPLEMENTED"
	CodeObservationStale       Code = "OBSERVATION_STALE"
	CodeOperationUncertain     Code = "OPERATION_UNCERTAIN"
	CodePreconditionRequired   Code = "PRECONDITION_REQUIRED"
	CodeIdempotencyKeyRequired Code = "IDEMPOTENCY_KEY_REQUIRED"
	CodeIdempotencyKeyReused   Code = "IDEMPOTENCY_KEY_REUSED"
	CodePayloadTooLarge        Code = "PAYLOAD_TOO_LARGE"
	CodeMalformedBody          Code = "MALFORMED_BODY"
	CodeUnauthorized           Code = "UNAUTHORIZED"
	CodeUnsupportedMediaType   Code = "UNSUPPORTED_MEDIA_TYPE"
	CodeMethodNotAllowed       Code = "METHOD_NOT_ALLOWED"
	CodeTimeout                Code = "TIMEOUT"
	CodeServerBusy             Code = "SERVER_BUSY"
	CodeInternal               Code = "INTERNAL"
)

type def struct {
	status int
	retry  RetryClass
}

var (
	declared = map[Code]bool{}
	defs     = map[Code]def{}
)

// Declare registers a wire code without a mapping. Domain packages call it
// from init for their own codes; Declare panics on duplicates so a copy-pasted
// vocabulary fails the first test run instead of drifting silently.
func Declare(code Code) {
	if declared[code] {
		panic(fmt.Sprintf("errs: duplicate declaration of %s", code))
	}
	declared[code] = true
}

// Define attaches the fixed HTTP status and retry class to a declared code.
// The status must be a positive, non-zero value; Define panics otherwise.
func Define(code Code, status int, retry RetryClass) {
	if !declared[code] {
		panic(fmt.Sprintf("errs: Define of undeclared code %s", code))
	}
	if _, dup := defs[code]; dup {
		panic(fmt.Sprintf("errs: duplicate definition of %s", code))
	}
	if status <= 0 || status > 599 {
		panic(fmt.Sprintf("errs: code %s has invalid HTTP status %d", code, status))
	}
	if retry == "" {
		panic(fmt.Sprintf("errs: code %s has empty retry class", code))
	}
	defs[code] = def{status: status, retry: retry}
}

// Validate is called at process startup: every declared code must carry its
// definition, so a vocabulary row dropped in a merge cannot reach the wire as
// a misleading 500. The process must refuse to boot on its error.
func Validate() error {
	var missing []string
	for code := range declared {
		if _, ok := defs[code]; !ok {
			missing = append(missing, string(code))
		}
	}
	if len(missing) == 0 {
		return nil
	}
	sort.Strings(missing)
	return fmt.Errorf("errs: %d declared code(s) without status mapping: %v", len(missing), missing)
}

// All enumerates every registered wire code (alphabetical). It is the
// registry's enumeration exit for gate tests: apidoc's registry→manifest
// reverse pin iterates it, so a Declare that skips the manifest/spec mirror
// fails the gate instead of silently escaping the public vocabulary (the
// maps stay private to keep registration init-only).
func All() []Code {
	out := make([]Code, 0, len(declared))
	for code := range declared {
		out = append(out, code)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func init() {
	table := []struct {
		code   Code
		status int
		retry  RetryClass
	}{
		// Version conflict answers REPLAN: the client must re-read and
		// re-submit, never retry blind (architecture.md §3.2 Clean/Changed).
		{CodeVersionConflict, http.StatusConflict, Replan},
		// Unknown observation (architecture.md §3.2: Unknown 是观察缺失或
		// 过期): refuse to act without fresh evidence; refresh and retry.
		{CodeObservationStale, http.StatusConflict, RetryRead},
		// Uncertain result (§12 结果不明): 503 carrying the original task
		// query references — poll, never re-dispatch (§9).
		{CodeOperationUncertain, http.StatusServiceUnavailable, Uncertain},

		{CodeDependencyBlocked, http.StatusConflict, Blocked},
		{CodeAlreadyExists, http.StatusConflict, Terminal},
		{CodeOperationInProgress, http.StatusConflict, Blocked},
		{CodeNotFound, http.StatusNotFound, Terminal},
		{CodePermissionDenied, http.StatusForbidden, Blocked},
		{CodeSchemaInvalid, http.StatusUnprocessableEntity, Terminal},
		{CodeUnsupported, http.StatusUnprocessableEntity, Terminal},
		{CodeNotImplemented, http.StatusNotImplemented, Terminal},
		{CodePreconditionRequired, http.StatusPreconditionRequired, Terminal},
		{CodeIdempotencyKeyRequired, http.StatusBadRequest, Terminal},
		{CodeIdempotencyKeyReused, http.StatusConflict, Replan},
		{CodePayloadTooLarge, http.StatusRequestEntityTooLarge, Terminal},
		{CodeMalformedBody, http.StatusBadRequest, Terminal},
		{CodeUnauthorized, http.StatusUnauthorized, Terminal},
		{CodeUnsupportedMediaType, http.StatusUnsupportedMediaType, Terminal},
		{CodeMethodNotAllowed, http.StatusMethodNotAllowed, Terminal},
		{CodeTimeout, http.StatusGatewayTimeout, RetryRead},
		{CodeServerBusy, http.StatusServiceUnavailable, RetryRead},
		{CodeInternal, http.StatusInternalServerError, Terminal},
	}
	for _, e := range table {
		Declare(e.code)
		Define(e.code, e.status, e.retry)
	}
}

// HTTPStatus maps a code to its fixed HTTP status. Unknown codes map to 500
// so a code without a mapping can never leak as a misleading success-class
// status; Validate catches the gap at startup instead.
func (c Code) HTTPStatus() int {
	if d, ok := defs[c]; ok {
		return d.status
	}
	return http.StatusInternalServerError
}

// RetryClass projects a code onto the retry vocabulary; unclassified codes
// are TERMINAL (see RetryClass).
func (c Code) RetryClass() RetryClass {
	if d, ok := defs[c]; ok {
		return d.retry
	}
	return Terminal
}

// Error is the typed error carried through every layer. Details holds small,
// non-secret key/value context for the API error body — underlying errors
// must never leak credentials or host-sensitive information (§12).
type Error struct {
	Code    Code
	Message string
	Details map[string]string
}

// Error implements the error interface as "<code>: <message>".
func (e *Error) Error() string {
	return string(e.Code) + ": " + e.Message
}

// E builds a typed *Error. details are alternating key/value pairs ("uid",
// uid, ...); a trailing key without a value is ignored. Never return nil from
// E: pass plain errors through call sites instead.
func E(code Code, msg string, details ...string) *Error {
	e := &Error{Code: code, Message: msg}
	if len(details) >= 2 {
		e.Details = make(map[string]string, len(details)/2)
		for i := 0; i+1 < len(details); i += 2 {
			e.Details[details[i]] = details[i+1]
		}
	}
	return e
}

// Is reports whether err carries code, unwrapping through wrapped errors.
// A nil err never matches, not even against itself.
func Is(err error, code Code) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Code == code
	}
	return false
}

// Body is the wire shape of one error inside the API envelope.
type Body struct {
	Code    Code              `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details,omitempty"`
}

// Envelope is the API error envelope: {"error":{"code","message","details"}}.
type Envelope struct {
	Error Body `json:"error"`
}

// Envelope renders the wire envelope for this error.
func (e *Error) Envelope() Envelope {
	return Envelope{Error: Body{Code: e.Code, Message: e.Message, Details: e.Details}}
}
