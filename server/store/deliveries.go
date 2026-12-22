package store

import "github.com/knotia-project/knotia/server/model"

// UpdateDelivery applies fn to the delivery with the given ID. It reports
// whether a matching delivery was found.
func (m *Memory) UpdateDelivery(id string, fn func(*model.Delivery)) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.deliveries {
		if m.deliveries[i].ID == id {
			fn(&m.deliveries[i])
			return true
		}
	}
	return false
}
