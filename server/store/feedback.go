package store

import "github.com/knotia-project/knotia/server/model"

// AddFeedback stores a new feedback submission.
func (m *Memory) AddFeedback(f *model.Feedback) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.feedback[f.ID]; exists {
		return ErrConflict
	}
	cp := *f
	m.feedback[cp.ID] = &cp
	m.feedbackOrder = append(m.feedbackOrder, cp.ID)
	return nil
}

// GetFeedback returns a feedback record by ID.
func (m *Memory) GetFeedback(id string) (*model.Feedback, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.feedback[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *f
	return &cp, nil
}

// SaveFeedback replaces an existing feedback record.
func (m *Memory) SaveFeedback(f *model.Feedback) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.feedback[f.ID]; !ok {
		return ErrNotFound
	}
	cp := *f
	m.feedback[cp.ID] = &cp
	return nil
}

// ListFeedback returns feedback submitted by accountID, newest first.
func (m *Memory) ListFeedback(accountID string) []model.Feedback {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Feedback, 0)
	for i := len(m.feedbackOrder) - 1; i >= 0; i-- {
		if f := m.feedback[m.feedbackOrder[i]]; f != nil && f.AccountID == accountID {
			out = append(out, *f)
		}
	}
	return out
}

// ListAllFeedback returns all feedback submissions, newest first.
func (m *Memory) ListAllFeedback() []model.Feedback {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.Feedback, 0, len(m.feedbackOrder))
	for i := len(m.feedbackOrder) - 1; i >= 0; i-- {
		if f := m.feedback[m.feedbackOrder[i]]; f != nil {
			out = append(out, *f)
		}
	}
	return out
}
