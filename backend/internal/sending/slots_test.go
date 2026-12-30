package sending

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/provider"
)

const spacing = time.Second / messagesPerSecond

func TestWorkersShareTheSlots(t *testing.T) {
	const workers, slotsEach = 3, 20
	pool := dbtest.New(t)
	start := nextSlot(t, pool, contact.SMS)
	began := time.Now()

	var running sync.WaitGroup
	for range workers {
		w := newWorker(pool, nil)
		for range slotsEach {
			running.Go(func() {
				if pause, err := w.waitForSlot(t.Context(), contact.SMS); err != nil || pause != 0 {
					t.Errorf("waitForSlot = %v, %v", pause, err)
				}
			})
		}
	}
	running.Wait()

	// The last slot begins one spacing before the next free one.
	const atLeast = (workers*slotsEach - 1) * spacing
	if took := time.Since(began); took < atLeast {
		t.Errorf("%d slots took %v, want at least %v", workers*slotsEach, took, atLeast)
	}
	if got := nextSlot(t, pool, contact.SMS).Sub(start); got < atLeast {
		t.Errorf("the slots span %v, want at least %v", got, atLeast)
	}
	if other := nextSlot(t, pool, contact.Email); other.After(began) {
		t.Error("slots for SMS were taken from the emails")
	}
}

// A process that stalls would use all of its slots at once when it goes on.
func TestWorkerHoldsOneSlotPerChannel(t *testing.T) {
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), "update send_slots set next_slot = clock_timestamp() + interval '4 seconds'"); err != nil {
		t.Fatalf("take the next seconds: %v", err)
	}
	before := nextSlot(t, pool, contact.SMS)
	w := newWorker(pool, nil)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	var running sync.WaitGroup
	for range workersPerChannel {
		running.Go(func() {
			if _, err := w.waitForSlot(ctx, contact.SMS); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("waitForSlot returned %v, want %v", err, context.DeadlineExceeded)
			}
		})
	}
	running.Wait()

	if got := nextSlot(t, pool, contact.SMS).Sub(before).Round(time.Millisecond); got != spacing.Round(time.Millisecond) {
		t.Errorf("%d waiting messages took slots for %v, want one slot of %v", workersPerChannel, got, spacing)
	}
}

// The times in the table are then far ahead. Waiting for them would use up all attempts
// of a message without a single request.
func TestClockWasSetBack(t *testing.T) {
	for name, change := range map[string]string{
		"after messages were sent": "update send_slots set next_slot = clock_timestamp() + interval '15 minutes'",
		"after a pause":            "update send_slots set paused_until = clock_timestamp() + interval '2 hours'",
	} {
		t.Run(name, func(t *testing.T) {
			pool, key := oneMessage(t)
			if _, err := pool.Exec(t.Context(), change); err != nil {
				t.Fatalf("set the clock back: %v", err)
			}
			w := newWorker(pool, nil)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if pause, err := w.waitForSlot(ctx, contact.SMS); err != nil || pause != 0 {
				t.Fatalf("waitForSlot = %v, %v, want a slot at once", pause, err)
			}
			if ahead := time.Until(nextSlot(t, pool, contact.SMS)); ahead > time.Second {
				t.Errorf("the next slot is still %v ahead", ahead)
			}
			fake := &fakeProvider{}
			if err := work(t, pool, fake, key, 1); err != nil || len(fake.requests) != 1 {
				t.Errorf("Work = %v after %d requests, want 1", err, len(fake.requests))
			}
		})
	}
}

func TestLongestPauseIsKept(t *testing.T) {
	w := newWorker(dbtest.New(t), nil)
	if err := w.pauseChannel(t.Context(), contact.SMS, time.Hour); err != nil {
		t.Fatalf("pauseChannel: %v", err)
	}
	if pause, err := w.waitForSlot(t.Context(), contact.SMS); err != nil || pause < 59*time.Minute {
		t.Errorf("waitForSlot = %v, %v, want a pause of an hour", pause, err)
	}
}

// A 429 is meant for the channel, not for the message. It costs no attempt, and the
// other messages of the channel wait without asking the provider.
func TestWorkPausesTheChannelOfABusyProvider(t *testing.T) {
	const pause = 5 * time.Second
	pool := dbtest.New(t)
	campaignID := newCampaign(t, pool)
	addUser(t, pool, 1)
	addUser(t, pool, 2)
	add(t, pool, campaignID, sms(1), sms(2), email(1))
	busy := &fakeProvider{err: &provider.BusyError{RetryAfter: pause}}

	var next time.Time
	for i, key := range []string{keyOf(campaignID, sms(1)), keyOf(campaignID, sms(2)), keyOf(campaignID, sms(1))} {
		wait := snoozed(t, work(t, pool, busy, key, maxAttempts))
		if wait < pause-time.Second || wait > pause {
			t.Errorf("run %d waits %v, want about %v", i, wait, pause)
		}
		if got := status(t, pool, key); got != "pending" || maybeDelivered(t, pool, key) {
			t.Errorf("run %d: status = %s, maybe delivered = %v", i, got, maybeDelivered(t, pool, key))
		}
		// Otherwise the channel would stand still for longer than the provider wants.
		if slot := nextSlot(t, pool, contact.SMS); i > 0 && !slot.Equal(next) {
			t.Errorf("run %d took a slot during the pause", i)
		} else {
			next = slot
		}
	}
	if len(busy.requests) != 1 {
		t.Errorf("the busy provider got %d requests, want 1", len(busy.requests))
	}

	ready := &fakeProvider{}
	if err := work(t, pool, ready, keyOf(campaignID, email(1)), 1); err != nil || len(ready.requests) != 1 {
		t.Errorf("an email waits for the SMS: %v", err)
	}
	if _, err := pool.Exec(t.Context(), "update send_slots set paused_until = now()"); err != nil {
		t.Fatalf("end the pause: %v", err)
	}
	if err := work(t, pool, ready, keyOf(campaignID, sms(1)), maxAttempts); err != nil || status(t, pool, keyOf(campaignID, sms(1))) != "sent" {
		t.Errorf("after the pause: %v", err)
	}
}

func TestBusyProviderDoesNotHideALostAnswer(t *testing.T) {
	pool := dbtest.New(t)
	campaignID := newCampaign(t, pool)
	addUser(t, pool, 1)
	add(t, pool, campaignID, sms(1))
	key := keyOf(campaignID, sms(1))

	if err := work(t, pool, &fakeProvider{err: errors.New("lost")}, key, 1); err == nil {
		t.Fatal("Work reported no error")
	}
	snoozed(t, work(t, pool, &fakeProvider{err: &provider.BusyError{RetryAfter: time.Second}}, key, 2))
	if !maybeDelivered(t, pool, key) {
		t.Error("the message no longer counts as maybe delivered")
	}
}

// The provider may ask for the pause while a message already waits for its slot.
func TestPauseStopsAMessageWithASlot(t *testing.T) {
	pool := dbtest.New(t)
	campaignID := newCampaign(t, pool)
	addUser(t, pool, 1)
	add(t, pool, campaignID, sms(1))
	if _, err := pool.Exec(t.Context(), "update send_slots set next_slot = clock_timestamp() + interval '1 second'"); err != nil {
		t.Fatalf("take the next second: %v", err)
	}
	before := nextSlot(t, pool, contact.SMS)
	fake := &fakeProvider{}
	key := keyOf(campaignID, sms(1))
	result := make(chan error, 1)
	go func() { result <- workJob(t, pool, fake, key, 1, time.Now().Add(-lifetime+20*time.Second)) }()
	for nextSlot(t, pool, contact.SMS).Equal(before) {
		select {
		case err := <-result:
			t.Fatalf("Work returned %v without taking a slot", err)
		case <-time.After(5 * time.Millisecond):
		}
	}

	// A second, shorter pause must not end the first one.
	for _, pause := range []time.Duration{time.Minute, time.Millisecond} {
		if err := newWorker(pool, nil).pauseChannel(t.Context(), contact.SMS, pause); err != nil {
			t.Fatalf("pauseChannel: %v", err)
		}
	}

	if wait := snoozed(t, <-result); wait < 10*time.Second || wait > 20*time.Second {
		t.Errorf("waits %v, want the 20 seconds that are left of its hour", wait)
	}
	if len(fake.requests) > 0 || maybeDelivered(t, pool, key) {
		t.Errorf("%d requests during the pause, maybe delivered = %v", len(fake.requests), maybeDelivered(t, pool, key))
	}
}

// Otherwise a provider that is always busy would keep a campaign open forever.
func TestMessageLivesForAnHour(t *testing.T) {
	pool := dbtest.New(t)
	campaignID := newCampaign(t, pool)
	addUser(t, pool, 1)
	addUser(t, pool, 2)
	add(t, pool, campaignID, sms(1), sms(2), email(1))
	fake := &fakeProvider{err: &provider.BusyError{RetryAfter: time.Minute}}

	// The first message gets the 429, the second one finds the channel paused.
	almost := time.Now().Add(-lifetime + 10*time.Second)
	for _, m := range []Message{sms(1), sms(2)} {
		if wait := snoozed(t, workJob(t, pool, fake, keyOf(campaignID, m), 1, almost)); wait > 10*time.Second {
			t.Errorf("message %d waits %v although only 10 seconds are left", m.UserID, wait)
		}
	}
	if _, err := pool.Exec(t.Context(), "update messages set maybe_delivered = true where user_id = 2"); err != nil {
		t.Fatalf("lose an answer: %v", err)
	}
	for want, m := range map[string]Message{"failed": sms(1), "unknown": sms(2)} {
		key := keyOf(campaignID, m)
		if err := workJob(t, pool, fake, key, 1, time.Now().Add(-lifetime)); err != nil || status(t, pool, key) != want {
			t.Errorf("after an hour: %v, status = %s, want %s", err, status(t, pool, key), want)
		}
	}
	if len(fake.requests) != 1 {
		t.Errorf("%d requests, want 1", len(fake.requests))
	}
}

// snoozed returns how long the queue has to wait before it calls Work again without
// counting an attempt.
func snoozed(t *testing.T, err error) time.Duration {
	t.Helper()
	var snooze *river.JobSnoozeError
	if !errors.As(err, &snooze) {
		t.Fatalf("Work returned %v, want a pause", err)
	}
	return snooze.Duration
}

func nextSlot(t *testing.T, pool *pgxpool.Pool, channel contact.Channel) (next time.Time) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), "select next_slot from send_slots where channel = $1", channel).Scan(&next); err != nil {
		t.Fatalf("read the next slot: %v", err)
	}
	return next
}
