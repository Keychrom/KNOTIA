package apub

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// apRetryJob is a pending ActivityPub delivery retry.
type apRetryJob struct {
	DeliveryID string
	AccountID  string
	InboxURL   string
	Activity   Activity
	Attempts   int
	NextAt     time.Time
}

var defaultAPRetryBackoff = []time.Duration{1 * time.Minute, 5 * time.Minute, 30 * time.Minute}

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

// Start runs the ActivityPub retry worker until ctx is cancelled.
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

func loadAPRetryJobs(st interface {
	ListDeliveryRetries() []model.DeliveryRetry
}) []*apRetryJob {
	persisted := st.ListDeliveryRetries()
	if len(persisted) == 0 {
		return nil
	}
	out := make([]*apRetryJob, 0, len(persisted))
	for _, job := range persisted {
		if job.Protocol != model.ProtocolActivityPub {
			continue
		}
		var act Activity
		if err := json.Unmarshal(job.Activity, &act); err != nil {
			continue
		}
		out = append(out, &apRetryJob{
			DeliveryID: job.DeliveryID,
			AccountID:  job.AccountID,
			InboxURL:   job.Domain,
			Activity:   act,
			Attempts:   job.Attempts,
			NextAt:     job.NextAttemptAt,
		})
	}
	return out
}

func (s *Service) persistRetryJob(job *apRetryJob) {
	if job == nil {
		return
	}
	raw, err := json.Marshal(job.Activity)
	if err != nil {
		return
	}
	s.store.SaveDeliveryRetry(&model.DeliveryRetry{
		DeliveryID:    job.DeliveryID,
		Protocol:      model.ProtocolActivityPub,
		AccountID:     job.AccountID,
		Domain:        job.InboxURL,
		Activity:      raw,
		Attempts:      job.Attempts,
		NextAttemptAt: job.NextAt,
	})
}

// recordDelivery stores a delivery record and, when it failed with a known
// inbox, schedules a persistent retry.
func (s *Service) recordDelivery(accountID, inboxURL string, activity Activity, d *model.Delivery) {
	if d == nil {
		return
	}
	s.store.AddDelivery(*d)
	if d.Status != model.DeliveryFailed || inboxURL == "" || accountID == "" {
		return
	}
	s.scheduleRetry(d, accountID, inboxURL, activity)
}

func (s *Service) scheduleRetry(d *model.Delivery, accountID, inboxURL string, activity Activity) {
	s.retryMu.Lock()
	defer s.retryMu.Unlock()
	if len(s.retryBackoff) == 0 {
		return
	}
	next := s.clock().Add(s.retryBackoff[0])
	job := &apRetryJob{
		DeliveryID: d.ID,
		AccountID:  accountID,
		InboxURL:   inboxURL,
		Activity:   activity,
		Attempts:   1,
		NextAt:     next,
	}
	s.retryQueue = append(s.retryQueue, job)
	s.persistRetryJob(job)
	d.Attempts = 1
	d.NextAttemptAt = &next
	d.DeadLetter = false
	s.store.UpdateDelivery(d.ID, func(del *model.Delivery) {
		del.Attempts = 1
		n := next
		del.NextAttemptAt = &n
		del.DeadLetter = false
	})
}

// ProcessRetries attempts due ActivityPub deliveries. Successful retries mark
// the delivery delivered; retries that exhaust the backoff schedule become
// dead letters.
func (s *Service) ProcessRetries(ctx context.Context) {
	now := s.clock()
	s.retryMu.Lock()
	due := make([]*apRetryJob, 0)
	rest := make([]*apRetryJob, 0)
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
		account, err := s.store.GetAccount(job.AccountID)
		if err != nil {
			s.deadLetter(job.DeliveryID, job.Attempts+1, "account no longer exists")
			s.store.DeleteDeliveryRetry(job.DeliveryID)
			continue
		}
		err = s.deliverActivity(ctx, account, job.InboxURL, job.Activity)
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
			s.deadLetter(job.DeliveryID, attempts, err.Error()+" (retries exhausted)")
			s.store.DeleteDeliveryRetry(job.DeliveryID)
			s.logger.Warn("apub: delivery dead-lettered", "delivery", job.DeliveryID, "inbox", job.InboxURL, "attempts", attempts, "err", err)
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

func (s *Service) deadLetter(deliveryID string, attempts int, reason string) {
	s.store.UpdateDelivery(deliveryID, func(d *model.Delivery) {
		d.Status = model.DeliveryFailed
		d.Attempts = attempts
		d.Reason = reason
		d.NextAttemptAt = nil
		d.DeadLetter = true
	})
}
