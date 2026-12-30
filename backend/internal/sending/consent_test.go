package sending

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/provider"
)

// The first run ends without a final result. Whoever withdraws their consent before
// the second one gets no further request.
func TestConsentWithdrawnBetweenTwoRuns(t *testing.T) {
	tests := map[string]struct {
		firstAnswer error
		want        string
	}{
		"the provider did not take the message": {provider.ErrNotTaken, "skipped"},
		"the provider was busy":                 {&provider.BusyError{RetryAfter: time.Millisecond}, "skipped"},
		// It may have been delivered, and "skipped" would claim the opposite.
		"the answer was lost": {errors.New("connection lost"), "unknown"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pool, key := oneMessage(t)
			fake := &fakeProvider{err: tt.firstAnswer}
			if err := work(t, pool, fake, key, 1); err == nil {
				t.Fatal("the first run finished the message")
			}
			setConsent(t, pool, false)
			time.Sleep(5 * time.Millisecond) // The pause of the busy provider ends.

			fake.err = nil
			if err := work(t, pool, fake, key, 2); err != nil {
				t.Errorf("Work: %v", err)
			}

			if got := status(t, pool, key); got != tt.want || len(fake.requests) != 1 {
				t.Errorf("status = %s after %d requests, want %s after 1", got, len(fake.requests), tt.want)
			}
		})
	}
}

// The check belongs after the wait. Made before it, it would miss a withdrawal.
func TestConsentWithdrawnWhileWaitingForASlot(t *testing.T) {
	pool, key := oneMessage(t)
	if _, err := pool.Exec(t.Context(), "update send_slots set next_slot = clock_timestamp() + interval '1 second'"); err != nil {
		t.Fatalf("take the next second: %v", err)
	}
	before := nextSlot(t, pool, contact.SMS)
	fake := &fakeProvider{}
	result := make(chan error, 1)
	go func() { result <- work(t, pool, fake, key, 1) }()
	for nextSlot(t, pool, contact.SMS).Equal(before) {
		select {
		case err := <-result:
			t.Fatalf("Work returned %v without taking a slot", err)
		case <-time.After(5 * time.Millisecond):
		}
	}

	setConsent(t, pool, false)

	if err := <-result; err != nil {
		t.Errorf("Work: %v", err)
	}
	if got := status(t, pool, key); got != "skipped" || len(fake.requests) > 0 {
		t.Errorf("status = %s after %d requests, want skipped after none", got, len(fake.requests))
	}
}

// Consent that comes back is meant for later campaigns.
func TestSkippedMessageStaysSkipped(t *testing.T) {
	pool, key := oneMessage(t)
	fake := &fakeProvider{}
	for run, consent := range []bool{false, true} {
		setConsent(t, pool, consent)
		if err := work(t, pool, fake, key, run+1); err != nil {
			t.Errorf("Work: %v", err)
		}
		if got := status(t, pool, key); got != "skipped" || len(fake.requests) > 0 {
			t.Errorf("run %d: status = %s after %d requests, want skipped after none", run+1, got, len(fake.requests))
		}
	}
}

// oneMessage queues an SMS to user 1.
func oneMessage(t *testing.T) (pool *pgxpool.Pool, key string) {
	t.Helper()
	pool = dbtest.New(t)
	campaignID := newCampaign(t, pool)
	addUser(t, pool, 1)
	add(t, pool, campaignID, sms(1))
	return pool, keyOf(campaignID, sms(1))
}

func setConsent(t *testing.T, pool *pgxpool.Pool, consent bool) {
	t.Helper()
	if err := contact.SetConsent(t.Context(), pool, 1, contact.SMS, consent); err != nil {
		t.Fatalf("SetConsent: %v", err)
	}
}
