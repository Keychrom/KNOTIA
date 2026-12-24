package store

import "github.com/knotia-project/knotia/server/model"

// SaveDeliveryRetry stores or replaces a persisted delivery retry job.
func (m *Memory) SaveDeliveryRetry(job *model.DeliveryRetry) {
	if job == nil || job.DeliveryID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *job
	cp.Activity = append([]byte(nil), job.Activity...)
	m.retryJobs[cp.DeliveryID] = &cp
}

// DeleteDeliveryRetry removes a persisted delivery retry job.
func (m *Memory) DeleteDeliveryRetry(deliveryID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.retryJobs, deliveryID)
}

// GetDeliveryRetry returns a persisted delivery retry job by delivery ID.
func (m *Memory) GetDeliveryRetry(deliveryID string) (model.DeliveryRetry, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	job, ok := m.retryJobs[deliveryID]
	if !ok || job == nil {
		return model.DeliveryRetry{}, false
	}
	cp := *job
	cp.Activity = append([]byte(nil), job.Activity...)
	return cp, true
}

// ListDeliveryRetries returns persisted delivery retry jobs.
func (m *Memory) ListDeliveryRetries() []model.DeliveryRetry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.DeliveryRetry, 0, len(m.retryJobs))
	for _, job := range m.retryJobs {
		if job == nil {
			continue
		}
		cp := *job
		cp.Activity = append([]byte(nil), job.Activity...)
		out = append(out, cp)
	}
	return out
}
