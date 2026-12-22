package s3gateway

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// planFileIO is the narrow filesystem seam needed to verify ambiguous plan
// publication and restore outcomes. The production writer is atomic and synced.
type planFileIO struct {
	readFile  func(string) ([]byte, error)
	writeFile func(string, []byte, os.FileMode) error
}

func productionPlanFileIO() planFileIO {
	return planFileIO{readFile: os.ReadFile, writeFile: writePlanFileAtomic}
}

func (c *Control) planFiles() planFileIO {
	files := c.planIO
	if files.readFile == nil {
		files.readFile = os.ReadFile
	}
	if files.writeFile == nil {
		files.writeFile = writePlanFileAtomic
	}
	return files
}

// writePlanFileAtomic publishes a same-directory temporary file only after the
// bytes are synced. A directory sync error is returned even though rename may
// already be visible; callers must re-read the destination before recovery.
func writePlanFileAtomic(path string, body []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tmpPath := tmp.Name()
	open := true
	defer func() {
		if open {
			_ = tmp.Close()
		}
		_ = os.Remove(tmpPath)
	}()

	if err := tmp.Chmod(mode); err != nil {
		return fmt.Errorf("chmod temporary file: %w", err)
	}
	n, err := tmp.Write(body)
	if err != nil {
		return fmt.Errorf("write temporary file: %w", err)
	}
	if n != len(body) {
		return io.ErrShortWrite
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync temporary file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		open = false
		return fmt.Errorf("close temporary file: %w", err)
	}
	open = false
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename temporary file: %w", err)
	}

	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open parent directory for sync: %w", err)
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		return fmt.Errorf("sync parent directory: %w", syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close parent directory: %w", closeErr)
	}
	return nil
}

type planWriteVerdict string

const (
	planRestored       planWriteVerdict = "restored"
	planUnchangedOld   planWriteVerdict = "unchanged-old"
	planUnchangedEmpty planWriteVerdict = "unchanged-absent"
	planNoBackup       planWriteVerdict = "kept-no-backup"
	planKeptDrift      planWriteVerdict = "kept-drift"
	planKeptUnreadable planWriteVerdict = "kept-unreadable"
	planRestoreFailed  planWriteVerdict = "restore-failed"
)

// adjudicatePlanWrite restores only when a fresh read proves that the current
// destination is still byte-for-byte the artifact from this attempt.
func (c *Control) adjudicatePlanWrite(files planFileIO, written, backup []byte, hasBackup bool) (planWriteVerdict, string) {
	current, err := files.readFile(c.PlanPath)
	if err != nil {
		if !hasBackup && errors.Is(err, os.ErrNotExist) {
			return planUnchangedEmpty, "the plan is still absent (this was a first landing); no service generation was touched"
		}
		return planKeptUnreadable, fmt.Sprintf("the current plan could not be read for restore adjudication (%v); the actual state is kept", err)
	}

	observed := digestOfBytes(current)
	switch {
	case bytes.Equal(current, written):
		if !hasBackup {
			return planNoBackup, fmt.Sprintf("the plan holds this attempt's bytes (%q), and no previous plan existed to restore; the file is kept and no service generation was touched", observed)
		}
		if err := files.writeFile(c.PlanPath, backup, 0o640); err != nil {
			return planRestoreFailed, fmt.Sprintf("the plan still held this attempt's bytes (%q), but restoring the previous plan failed (%v); re-observe before retrying", observed, err)
		}
		restored, err := files.readFile(c.PlanPath)
		if err != nil {
			return planRestoreFailed, fmt.Sprintf("the previous plan restore could not be read back (%v); file state remains unproven", err)
		}
		if !bytes.Equal(restored, backup) {
			return planRestoreFailed, fmt.Sprintf("the previous plan restore did not read back byte-for-byte (expected %q, observed %q); file state remains unproven", digestOfBytes(backup), digestOfBytes(restored))
		}
		return planRestored, fmt.Sprintf("the previous plan was restored and read back byte-for-byte (digest %q); no service generation was touched", digestOfBytes(backup))
	case hasBackup && bytes.Equal(current, backup):
		return planUnchangedOld, fmt.Sprintf("the plan still holds the previous bytes (digest %q); the new artifact did not land and no service generation was touched", observed)
	default:
		return planKeptDrift, fmt.Sprintf("the plan differs from both this attempt (%q) and the previous bytes (observed %q); external state is kept without overwrite", digestOfBytes(written), observed)
	}
}

func (c *Control) planWriteFailure(files planFileIO, art Artifact, backup []byte, hasBackup bool, cause error, stage string) (ApplyReceipt, error) {
	verdict, detail := c.adjudicatePlanWrite(files, []byte(art.Body), backup, hasBackup)
	return ApplyReceipt{
		State:  StateUnknown,
		Err:    cause,
		Detail: stage + "; restore adjudication (" + string(verdict) + "): " + detail + "; the previous service handle was left untouched",
	}, nil
}
