//go:build !linux

package helper

import "naslo/internal/errs"

// The file.write production action requires Linux descriptor-relative
// no-follow operations. Other platforms fail closed until they provide the
// same path-identity guarantee.
func writeFileAtomicSecure(_ []string, _ string, _ []byte, _ uint32) (FileWriteResult, error) {
	return FileWriteResult{}, errs.E(errs.CodeUnsupported,
		"helper: secure file.write is unavailable without Linux no-follow directory operations")
}
