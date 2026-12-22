package protection

// external_memory_test.go — 登记簿端口的进程内实现,测试专用替身。生产
// 装配自 SQLite 落地(cmd/nasd wiring 只用 external_store_sqlite.go)后,
// 这个内存版不再有任何生产引用:它作为 external_store_sqlite_test.go
// 「SQLite 版语义契约逐字等价」钉测的对照实现留在测试面(memory 版没有
// 独立的正确性来源,它的价值就是被对照)。

import (
	"context"
	"sync"

	"naslo/internal/errs"
)

// MemoryExternalRepoStore 是登记簿端口的进程内测试替身:并发安全;
// (Engine, Location) 唯一性在此强制(SQLite 版同契约)。
type MemoryExternalRepoStore struct {
	mu   sync.RWMutex
	rows map[string]ExternalRepoEntry
	seq  []string // insertion order keeps List deterministic
}

// NewMemoryExternalRepoStore builds the in-process registry.
func NewMemoryExternalRepoStore() *MemoryExternalRepoStore {
	return &MemoryExternalRepoStore{rows: map[string]ExternalRepoEntry{}}
}

// Put inserts or replaces by UID; the (Engine, Location) key is unique
// across UIDs (登记去重:同一真实仓库只登记一份,provider_instances
// 同精神)。
func (m *MemoryExternalRepoStore) Put(_ context.Context, entry ExternalRepoEntry, _ ...ExternalRepoAuditContext) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if prev, ok := m.rows[entry.UID]; ok && (prev.Engine != entry.Engine || prev.Location != entry.Location) {
		return errs.E(errs.CodeInternal,
			"external repo registry: UID reuse across different (engine, location)",
			"uid", entry.UID)
	}
	for uid, row := range m.rows {
		if uid != entry.UID && row.Engine == entry.Engine && row.Location == entry.Location {
			return errs.E(errs.CodeAlreadyExists,
				"this repository location is already registered under another registration",
				"location", entry.Location, "engine", entry.Engine)
		}
	}
	if _, ok := m.rows[entry.UID]; !ok {
		m.seq = append(m.seq, entry.UID)
	}
	m.rows[entry.UID] = entry
	return nil
}

// Get reads one registration back.
func (m *MemoryExternalRepoStore) Get(_ context.Context, uid string) (ExternalRepoEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.rows[uid]
	if !ok {
		return ExternalRepoEntry{}, errs.E(errs.CodeNotFound, "no external repo registration under this uid", "uid", uid)
	}
	return row, nil
}

// List reads every registration (insertion order, defensive copy).
func (m *MemoryExternalRepoStore) List(_ context.Context) ([]ExternalRepoEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]ExternalRepoEntry, 0, len(m.seq))
	for _, uid := range m.seq {
		out = append(out, m.rows[uid])
	}
	return out, nil
}

// Delete removes the registration row (停止管理:仓库本体不在本端口的
// 能力内,也不在本端口的授权内;生产 SQLite 版在同一事务另行销毁该行
// 铸出的密封信封 naslo-iwjf——内存替身不持有信封,等价钉测只对照行
// 级 typed 行为)。
func (m *MemoryExternalRepoStore) Delete(_ context.Context, uid string, _ ...ExternalRepoAuditContext) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.rows[uid]; !ok {
		return errs.E(errs.CodeNotFound, "no external repo registration under this uid", "uid", uid)
	}
	delete(m.rows, uid)
	for i, x := range m.seq {
		if x == uid {
			m.seq = append(m.seq[:i], m.seq[i+1:]...)
			break
		}
	}
	return nil
}
