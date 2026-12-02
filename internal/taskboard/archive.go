package taskboard

import (
	"errors"
	"os"
	"sort"
	"strings"
)

const archivePrefix = "browser-task-archive-"

// Closed task records are archived individually. Their IDs and receipts are
// never evicted merely to recover an active slot.
func (m *Manager) archived(id string) (Task, error) {
	var t Task
	if e := m.st.Read(archivePrefix+id, &t); e != nil {
		return Task{}, e
	}
	if t.ID != id || t.State != "closed" || !t.Archived || Validate(t.Definition) != nil || len(t.Receipts) > MaxReceipts {
		return Task{}, errors.New("invalid archived task")
	}
	return clone(t), nil
}
func (m *Manager) Archive(id string, revision uint64) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.db.Tasks[id]
	if !ok {
		return m.archived(id)
	}
	if t.State != "closed" || t.Revision != revision {
		return Task{}, ErrConflict
	}
	t = clone(t)
	t.Archived = true
	if e := m.st.Write(archivePrefix+id, t); e != nil {
		return Task{}, e
	}
	next := database{Version: 1, Tasks: map[string]Task{}}
	for k, v := range m.db.Tasks {
		if k != id {
			next.Tasks[k] = v
		}
	}
	// A crash after the archive write leaves the closed active record visible;
	// retrying the archive is harmless. Never remove the registry entry first.
	if e := m.st.Write("browser-tasks", next); e != nil {
		return Task{}, e
	}
	m.db = next
	return clone(t), nil
}
func (m *Manager) Archived(session, after string, limit int) ([]Task, error) {
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	entries, e := os.ReadDir(m.st.Root)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for _, v := range entries {
		if !v.IsDir() && strings.HasPrefix(v.Name(), archivePrefix) && strings.HasSuffix(v.Name(), ".json") {
			id := strings.TrimSuffix(strings.TrimPrefix(v.Name(), archivePrefix), ".json")
			if id > after {
				ids = append(ids, id)
			}
		}
	}
	sort.Strings(ids)
	out := []Task{}
	for _, id := range ids {
		t, e := m.archived(id)
		if e != nil {
			return nil, e
		}
		if session == "" || t.Session == session {
			out = append(out, t)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
