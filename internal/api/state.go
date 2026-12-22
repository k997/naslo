package api

// Wizard state persistence: a file document, not a database table. The
// setup wizard's state is install-time presentation state (which steps
// were set/skipped, the chosen names), not a domain fact — the durable
// identity facts live in the identity domain's 0600 store files. Keeping
// it a file honours the issue's "能不加表就不加表": no v006 migration is
// needed, and the api layer (which archtest forbids from importing
// internal/sqlite) owns its own persistence.
//
// Persistence discipline mirrors the auth store (docs/lessons/): atomic
// rewrite — temp file + fsync + rename, mode 0600, directory 0700; the
// document loads fail-closed (jsonx.DecodeStrict refuses unknown fields,
// so a file this binary cannot fully read refuses to boot the wizard
// rather than booting half-blind). A missing file is the documented
// initial state (PENDING), not an error.

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// SetupStateFileName is the wizard state document inside the state dir.
const SetupStateFileName = "setup.json"

// SetupStateStore is the file-backed wizard state. The mutex serializes
// read-modify-write cycles so two concurrent step posts cannot interleave
// (the last rename wins as one whole document, never a merged half-state).
type SetupStateStore struct {
	mu   sync.Mutex
	path string
	dir  string
	now  func() time.Time
}

// NewSetupStateStore prepares dir (0700) and points at dir/setup.json.
func NewSetupStateStore(dir string) (*SetupStateStore, error) {
	if dir == "" {
		return nil, errs.E(errs.CodeInternal, "api: setup state requires a directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("api: create setup state directory: %w", err)
	}
	return &SetupStateStore{
		path: filepath.Join(dir, SetupStateFileName),
		dir:  dir,
		now:  time.Now,
	}, nil
}

// Load reads the state document. A missing file is the initial PENDING
// state; an unparsable document refuses fail-closed (SCHEMA_INVALID).
func (s *SetupStateStore) Load() (SetupState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *SetupStateStore) loadLocked() (SetupState, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return SetupState{Bootstrap: BootstrapStatePending}, nil
		}
		return SetupState{}, fmt.Errorf("api: read %s: %w", s.path, err)
	}
	var st SetupState
	if err := jsonx.DecodeStrict(data, &st); err != nil {
		// 信封词形零路径(naslo-semx1 腿⑦):这条 typed 消息逐字进 HTTP
		// 信封(浏览器控制台/代理日志可见),不携带数据目录的宿主绝对
		// 路径;诊断细节(哪个文件、什么形状违规)只留服务端日志。
		log.Printf("api: setup state document %s is unparsable: %v", s.path, err)
		return SetupState{}, errs.E(errs.CodeSchemaInvalid,
			"api: the setup state document is unparsable; details are in the server log")
	}
	if st.Bootstrap == "" {
		st.Bootstrap = BootstrapStatePending
	}
	return st, nil
}

// Update applies mutate to the loaded state and persists the result
// atomically. A persist failure leaves the file untouched (the rename is
// the commit point) and reports the error; memory follows the file on the
// next Load.
func (s *SetupStateStore) Update(mutate func(*SetupState) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.loadLocked()
	if err != nil {
		return err
	}
	if err := mutate(&st); err != nil {
		return err
	}
	st.UpdatedAt = jsonx.FormatTime(s.now().UTC())
	return s.persistLocked(st)
}

func (s *SetupStateStore) persistLocked(st SetupState) error {
	buf, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("api: encode %s: %w", s.path, err)
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("api: create %s: %w", tmp, err)
	}
	if _, err := f.Write(append(buf, '\n')); err != nil {
		_ = f.Close()
		return fmt.Errorf("api: write %s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("api: sync %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("api: close %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("api: rename %s: %w", tmp, err)
	}
	return nil
}
