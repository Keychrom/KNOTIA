package knp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

type retryJob struct {
	DeliveryID string
	Domain     string
	Activity   *Activity
	Attempts   int
	NextAt     time.Time
}

var defaultRetryBackoff = []time.Duration{1 * time.Minute, 5 * time.Minute, 30 * time.Minute}

// SetRetryBackoff overrides the retry delays (one entry per retry attempt).
func (s *Service) SetRetryBackoff(backoffs ...time.Duration) {
	s.retryMu.Lock()
	defer s.retryMu.Unlock()
	if len(backoffs) > 0 {
		s.retryBackoff = append([]time.Duration(nil), backoffs...)
	}
}

// SetRetryTick sets how often Start invokes ProcessRetries.
func (s *Service) SetRetryTick(d time.Duration) {
	if d > 0 {
		s.retryTick = d
	}
}

// Start runs the delivery retry worker until ctx is cancelled.
func (s *Service) Start(ctx context.Context) {
	tick := s.retryTick
	if tick <= 0 {
		tick = 15 * time.Second
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.ProcessRetries(ctx)
		}
	}
}

// persistRetryJob saves a retry job to the store snapshot so it survives a
// restart.
func (s *Service) persistRetryJob(job *retryJob) {
	if job == nil || job.Activity == nil {
		return
	}
	raw, err := json.Marshal(job.Activity)
	if err != nil {
		return
	}
	s.store.SaveDeliveryRetry(&model.DeliveryRetry{
		DeliveryID:    job.DeliveryID,
		Protocol:      model.ProtocolKnotia,
		Domain:        job.Domain,
		Activity:      raw,
		Attempts:      job.Attempts,
		NextAttemptAt: job.NextAt,
	})
}

// scheduleRetry queues a failed delivery for another attempt.
func (s *Service) scheduleRetry(d *model.Delivery, domain string, act *Activity) {
	if d == nil || act == nil || domain == "" {
		return
	}
	s.retryMu.Lock()
	defer s.retryMu.Unlock()
	if len(s.retryBackoff) == 0 {
		return
	}
	next := s.clock().Add(s.retryBackoff[0])
	d.Attempts = 1
	d.NextAttemptAt = &next
	d.DeadLetter = false
	actCopy := *act
	job := &retryJob{
		DeliveryID: d.ID, Domain: domain, Activity: &actCopy, Attempts: 1, NextAt: next,
	}
	s.retryQueue = append(s.retryQueue, job)
	s.persistRetryJob(job)
	s.store.UpdateDelivery(d.ID, func(del *model.Delivery) {
		del.Attempts = 1
		n := next
		del.NextAttemptAt = &n
		del.DeadLetter = false
	})
}

// ProcessRetries attempts due deliveries. Successful retries mark the delivery
// delivered; retries that exhaust the backoff schedule become dead letters for
// operator visibility.
func (s *Service) ProcessRetries(ctx context.Context) {
	now := s.clock()
	s.retryMu.Lock()
	due := make([]*retryJob, 0)
	rest := make([]*retryJob, 0)
	for _, job := range s.retryQueue {
		if !job.NextAt.After(now) {
			due = append(due, job)
		} else {
			rest = append(rest, job)
		}
	}
	s.retryQueue = rest
	backoffLen := len(s.retryBackoff)
	s.retryMu.Unlock()

	for _, job := range due {
		err := s.client.SendActivity(ctx, job.Domain, job.Activity)
		attempts := job.Attempts + 1
		if err == nil {
			s.store.UpdateDelivery(job.DeliveryID, func(d *model.Delivery) {
				d.Status = model.DeliveryDelivered
				d.Attempts = attempts
				d.Reason = fmt.Sprintf("delivered after %d attempts", attempts)
				d.NextAttemptAt = nil
				d.DeadLetter = false
				if d.RemoteObjectID == "" {
					d.RemoteObjectID = job.Activity.ID
				}
			})
			s.store.DeleteDeliveryRetry(job.DeliveryID)
			continue
		}
		if attempts-1 >= backoffLen {
			reason := err.Error() + " (retries exhausted)"
			s.store.UpdateDelivery(job.DeliveryID, func(d *model.Delivery) {
				d.Status = model.DeliveryFailed
				d.Attempts = attempts
				d.Reason = reason
				d.NextAttemptAt = nil
				d.DeadLetter = true
			})
			s.store.DeleteDeliveryRetry(job.DeliveryID)
			s.logger.Warn("knp: delivery dead-lettered", "delivery", job.DeliveryID, "domain", job.Domain, "attempts", attempts, "err", err)
			continue
		}
		next := now.Add(s.retryBackoff[attempts-1])
		job.Attempts = attempts
		job.NextAt = next
		s.store.UpdateDelivery(job.DeliveryID, func(d *model.Delivery) {
			d.Attempts = attempts
			n := next
			d.NextAttemptAt = &n
			d.Reason = err.Error()
		})
		s.persistRetryJob(job)
		s.retryMu.Lock()
		s.retryQueue = append(s.retryQueue, job)
		s.retryMu.Unlock()
	}
}
