package store

import (
	"sort"
	"strings"

	"github.com/knotia-project/knotia/server/model"
)

// SaveExternalIntegration inserts or updates an account's connection to an
// external chat service. Each account has at most one connection per provider.
func (m *Memory) SaveExternalIntegration(in *model.ExternalIntegration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if in == nil || strings.TrimSpace(in.AccountID) == "" || strings.TrimSpace(in.Provider) == "" {
		return ErrForbidden
	}
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	if existingID, ok := m.integrationByProvider[in.AccountID+"|"+in.Provider]; ok && existingID != in.ID {
		return ErrConflict
	}
	if _, exists := m.externalIntegrations[in.ID]; !exists {
		m.externalIntegrationOrder = append(m.externalIntegrationOrder, in.ID)
	}
	cp := model.CloneExternalIntegration(in)
	m.externalIntegrations[cp.ID] = &cp
	m.integrationByProvider[cp.AccountID+"|"+cp.Provider] = cp.ID
	return nil
}

// GetExternalIntegration returns the connection for accountID and provider.
func (m *Memory) GetExternalIntegration(accountID, provider string) (*model.ExternalIntegration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.integrationByProvider[accountID+"|"+strings.ToLower(strings.TrimSpace(provider))]
	if !ok {
		return nil, ErrNotFound
	}
	conn, ok := m.externalIntegrations[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := model.CloneExternalIntegration(conn)
	return &cp, nil
}

// GetExternalIntegrationByID returns a connection by its internal ID.
func (m *Memory) GetExternalIntegrationByID(id string) (*model.ExternalIntegration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	conn, ok := m.externalIntegrations[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := model.CloneExternalIntegration(conn)
	return &cp, nil
}

// ListExternalIntegrations returns every connection owned by accountID.
func (m *Memory) ListExternalIntegrations(accountID string) []model.ExternalIntegration {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.ExternalIntegration, 0)
	for _, id := range m.externalIntegrationOrder {
		conn := m.externalIntegrations[id]
		if conn != nil && conn.AccountID == accountID {
			out = append(out, model.CloneExternalIntegration(conn))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// DeleteExternalIntegration removes a connection by ID.
func (m *Memory) DeleteExternalIntegration(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	conn, ok := m.externalIntegrations[id]
	if !ok {
		return ErrNotFound
	}
	delete(m.externalIntegrations, id)
	delete(m.integrationByProvider, conn.AccountID+"|"+conn.Provider)
	for i, existing := range m.externalIntegrationOrder {
		if existing == id {
			m.externalIntegrationOrder = append(m.externalIntegrationOrder[:i], m.externalIntegrationOrder[i+1:]...)
			break
		}
	}
	return nil
}
