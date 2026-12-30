package sending

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/mockprovider"
	"smartcampaign/internal/provider"
)

// Two processes work the same queue, as docker-compose.yml starts them.
func TestRunSendsEveryMessageOnce(t *testing.T) {
	const users, processes = 40, 2

	pool := dbtest.New(t)
	campaignID := newCampaign(t, pool)
	var messages []Message
	for id := range int64(users) {
		addUser(t, pool, id)
		messages = append(messages, sms(id), email(id))
	}
	add(t, pool, campaignID, messages...)

	received := mockprovider.New(func(mockprovider.Message) mockprovider.Behavior {
		return mockprovider.Behavior{Latency: time.Millisecond}
	})
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		received.Handler().ServeHTTP(w, r)
	}))
	defer server.Close()
	client, err := provider.New(server.URL)
	if err != nil {
		t.Fatalf("provider.New: %v", err)
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, processes)
	for range processes {
		go func() { stopped <- Run(ctx, pool, client) }()
	}
	progress := waitUntilFinished(t, pool, campaignID)
	stop()
	for range processes {
		if err := <-stopped; err != nil {
			t.Errorf("Run: %v", err)
		}
	}

	if want := []Progress{{Channel: contact.SMS, Sent: users}, {Channel: contact.Email, Sent: users}}; !slices.Equal(progress, want) {
		t.Errorf("progress = %+v, want %+v", progress, want)
	}
	if got := requests.Load(); got != int64(len(messages)) {
		t.Errorf("the provider got %d requests for %d messages", got, len(messages))
	}
	delivered := map[string]mockprovider.Message{}
	for _, m := range received.Messages() {
		delivered[m.Key] = m
	}
	for _, m := range messages {
		key := keyOf(campaignID, m)
		want := mockprovider.Message{Key: key, Channel: m.Channel, To: m.Address, Subject: m.Subject, Body: m.Body}
		if delivered[key] != want {
			t.Errorf("delivered %+v, want %+v", delivered[key], want)
		}
	}
}

// Docker may stop a worker while it is sending. If the request were cut off, nobody
// would know whether the message was delivered.
func TestRunFinishesOpenRequestBeforeStopping(t *testing.T) {
	pool := dbtest.New(t)
	campaignID := newCampaign(t, pool)
	addUser(t, pool, 1)
	add(t, pool, campaignID, sms(1))
	started, answer := make(chan struct{}), make(chan struct{})
	slow := providerFunc(func(ctx context.Context) error {
		close(started)
		select {
		case <-answer:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- Run(ctx, pool, slow) }()
	<-started
	stop()
	select {
	case err := <-stopped:
		t.Fatalf("Run returned %v while a message was being sent", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(answer)

	if err := <-stopped; err != nil {
		t.Errorf("Run: %v", err)
	}
	if got := status(t, pool, keyOf(campaignID, sms(1))); got != "sent" {
		t.Errorf("status = %s, want sent", got)
	}
}

// A job can run more than once, for example after a crash. These tests call the
// worker directly, once for every run of the job.
func TestWork(t *testing.T) {
	const pending, sent, skipped, failed, unknown = "pending", "sent", "skipped", "failed", "unknown"
	const lostAnswer = "update messages set maybe_delivered = true;" // An earlier attempt got no answer.
	const noConsent = "update contacts set consent = false where user_id = 1 and channel = 'sms';"
	broken := errors.New("connection lost")

	tests := map[string]struct {
		prepare     string // Changes the database before the job runs.
		attempt     int    // The first one if it is missing.
		providerErr error
		wantErr     error
		wantStatus  string
		wantMaybe   bool // The message counts as maybe delivered.
		wantRequest bool
	}{
		"sends the message": {wantStatus: sent, wantMaybe: true, wantRequest: true},
		"skips an address that lost its consent": {
			prepare:    noConsent,
			wantStatus: skipped,
		},
		"does not know about an address that lost its consent after a lost answer": {
			prepare:    lostAnswer + noConsent,
			attempt:    2,
			wantStatus: unknown,
			wantMaybe:  true,
		},
		"skips an address that another user refused": {
			prepare: `insert into users values (2, '', 'Van');
				insert into contacts select 2, 'sms', address, false from contacts where user_id = 1 and channel = 'sms'`,
			wantStatus: skipped,
		},
		"skips an address that nobody has any more": {
			prepare:    "delete from contacts",
			wantStatus: skipped,
		},
		"ignores consent for another channel": {
			prepare:     "update contacts set consent = false where user_id = 1 and channel = 'email'",
			wantStatus:  sent,
			wantMaybe:   true,
			wantRequest: true,
		},
		"does not send a finished message again": {
			prepare:    "update messages set status = 'sent'",
			wantStatus: sent,
		},
		"tries again after a lost answer": {
			attempt:     4,
			providerErr: broken,
			wantErr:     broken,
			wantStatus:  pending,
			wantMaybe:   true,
			wantRequest: true,
		},
		"does not know after the last lost answer": {
			attempt:     5,
			providerErr: broken,
			wantStatus:  unknown,
			wantMaybe:   true,
			wantRequest: true,
		},
		"tries again if the provider did not take the message": {
			providerErr: provider.ErrNotTaken,
			wantErr:     provider.ErrNotTaken,
			wantStatus:  pending,
			wantRequest: true,
		},
		"fails if the provider never took the message": {
			attempt:     5,
			providerErr: provider.ErrNotTaken,
			wantStatus:  failed,
			wantRequest: true,
		},
		"does not know if only the last attempt certainly failed": {
			prepare:     lostAnswer,
			attempt:     5,
			providerErr: provider.ErrNotTaken,
			wantStatus:  unknown,
			wantMaybe:   true,
			wantRequest: true,
		},
		"does not repeat a message that the provider refuses": {
			providerErr: provider.ErrRefused,
			wantStatus:  failed,
			wantRequest: true,
		},
		"does not know if the provider refuses after a lost answer": {
			prepare:     lostAnswer,
			attempt:     2,
			providerErr: provider.ErrRefused,
			wantStatus:  unknown,
			wantMaybe:   true,
			wantRequest: true,
		},
		"does not know after a crash in the last attempt": {
			prepare:    lostAnswer,
			attempt:    6,
			wantStatus: unknown,
			wantMaybe:  true,
		},
		"fails without a request if the attempts ran out before": {
			attempt:    6,
			wantStatus: failed,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pool := dbtest.New(t)
			campaignID := newCampaign(t, pool)
			addUser(t, pool, 1)
			add(t, pool, campaignID, sms(1))
			if _, err := pool.Exec(t.Context(), tt.prepare); err != nil {
				t.Fatalf("prepare: %v", err)
			}
			fake := &fakeProvider{err: tt.providerErr}
			key := keyOf(campaignID, sms(1))

			err := work(t, pool, fake, key, max(tt.attempt, 1))

			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Work returned %v, want %v", err, tt.wantErr)
			}
			if got := status(t, pool, key); got != tt.wantStatus {
				t.Errorf("status = %s, want %s", got, tt.wantStatus)
			}
			if got := maybeDelivered(t, pool, key); got != tt.wantMaybe {
				t.Errorf("maybe delivered = %v, want %v", got, tt.wantMaybe)
			}
			var want []provider.Message
			if tt.wantRequest {
				want = []provider.Message{{Key: key, Channel: contact.SMS, To: sms(1).Address, Body: sms(1).Body}}
			}
			if !slices.Equal(fake.requests, want) {
				t.Errorf("requests = %+v, want %+v", fake.requests, want)
			}
		})
	}
}

// The provider can only recognize a repeated message if nothing about it changes.
func TestWorkRepeatsFailedMessageUnchanged(t *testing.T) {
	pool := dbtest.New(t)
	campaignID := newCampaign(t, pool)
	addUser(t, pool, 1)
	add(t, pool, campaignID, email(1))
	key := keyOf(campaignID, email(1))
	fake := &fakeProvider{err: errors.New("no answer")}

	if err := work(t, pool, fake, key, 1); err == nil {
		t.Fatal("Work reported no error, so the queue would not call it again")
	}
	fake.err = nil
	if err := work(t, pool, fake, key, 2); err != nil {
		t.Fatalf("second Work: %v", err)
	}

	if len(fake.requests) != 2 || fake.requests[0] != fake.requests[1] {
		t.Errorf("requests = %+v, want the same one twice", fake.requests)
	}
	if got := status(t, pool, key); got != "sent" {
		t.Errorf("status = %s, want sent", got)
	}
}

func TestAddWritesMessagesAndJobsTogether(t *testing.T) {
	pool := dbtest.New(t)
	campaignID := newCampaign(t, pool)
	addUser(t, pool, 1)
	queue := newQueue(t, pool)
	count := func(table string) (rows int) {
		if err := pool.QueryRow(t.Context(), "select count(*) from "+table).Scan(&rows); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return rows
	}

	broken := errors.New("approval failed after the messages were added")
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		if err := queue.Add(t.Context(), tx, campaignID, []Message{sms(1), email(1)}); err != nil {
			return err
		}
		return broken
	})
	if !errors.Is(err, broken) {
		t.Fatalf("Add: %v", err)
	}
	if messages, jobs := count("messages"), count("river_job"); messages != 0 || jobs != 0 {
		t.Errorf("%d messages and %d jobs are left after a rollback", messages, jobs)
	}

	add(t, pool, campaignID, sms(1), email(1))
	if got := count("messages"); got != 2 {
		t.Errorf("%d messages were added, want 2", got)
	}
	// After a crash in the last attempt, one more run writes down the result. Without
	// it the message would wait forever.
	if got := count(fmt.Sprintf("river_job where max_attempts > %d", maxAttempts)); got != 2 {
		t.Errorf("%d jobs may run more than %d times, want 2", got, maxAttempts)
	}
	// With a queue of its own, a slow channel does not hold up the other one.
	for _, queue := range []string{"sms", "email"} {
		if got := count("river_job where queue = '" + queue + "'"); got != 1 {
			t.Errorf("%d jobs were added to the queue %s, want 1", got, queue)
		}
	}
}

func TestReadProgress(t *testing.T) {
	pool := dbtest.New(t)
	campaignID, other := newCampaign(t, pool), newCampaign(t, pool)
	for id := range int64(6) {
		addUser(t, pool, id)
	}
	add(t, pool, other, sms(0))
	add(t, pool, campaignID, sms(0), sms(1), sms(2), sms(3), sms(4), sms(5), email(0))
	_, err := pool.Exec(t.Context(), `update messages
		set status = (array['pending', 'pending', 'sent', 'skipped', 'unknown', 'failed'])[user_id + 1]
		where campaign_id = $1`, campaignID)
	if err != nil {
		t.Fatalf("set statuses: %v", err)
	}

	got, err := ReadProgress(t.Context(), pool, campaignID.String())
	if err != nil {
		t.Fatalf("ReadProgress: %v", err)
	}
	want := []Progress{
		{Channel: contact.SMS, Pending: 2, Sent: 1, Skipped: 1, Unknown: 1, Failed: 1},
		{Channel: contact.Email, Pending: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("progress = %+v, want %+v", got, want)
	}

	draft := newCampaign(t, pool)
	for _, id := range []string{draft.String(), "not-a-uuid"} {
		if _, err := ReadProgress(t.Context(), pool, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("ReadProgress(%s) returned %v, want %v", id, err, ErrNotFound)
		}
	}
}

func TestFinished(t *testing.T) {
	done := Progress{Sent: 1, Skipped: 1, Unknown: 1, Failed: 1}
	if !Finished([]Progress{done, done}) {
		t.Error("not finished although no message is waiting")
	}
	if Finished([]Progress{done, {Pending: 1}}) {
		t.Error("finished although a message is waiting")
	}
}

type providerFunc func(ctx context.Context) error

func (f providerFunc) Send(ctx context.Context, _ provider.Message) error { return f(ctx) }

type fakeProvider struct {
	requests []provider.Message
	err      error
}

func (f *fakeProvider) Send(_ context.Context, message provider.Message) error {
	f.requests = append(f.requests, message)
	return f.err
}

func work(t *testing.T, pool *pgxpool.Pool, p Provider, key string, attempt int) error {
	t.Helper()
	return workJob(t, pool, p, key, attempt, time.Now())
}

func workJob(t *testing.T, pool *pgxpool.Pool, p Provider, key string, attempt int, approvedAt time.Time) error {
	t.Helper()
	row := &rivertype.JobRow{Attempt: attempt, CreatedAt: approvedAt}
	return newWorker(pool, p).Work(t.Context(), &river.Job[sendJob]{JobRow: row, Args: sendJob{key}})
}

func maybeDelivered(t *testing.T, pool *pgxpool.Pool, key string) (maybe bool) {
	t.Helper()
	err := pool.QueryRow(t.Context(), "select maybe_delivered from messages where idempotency_key = $1", key).Scan(&maybe)
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	return maybe
}

func sms(userID int64) Message {
	return Message{UserID: userID, Channel: contact.SMS, Address: fmt.Sprintf("+9050000000%02d", userID), Body: "Selam"}
}

func email(userID int64) Message {
	return Message{UserID: userID, Channel: contact.Email, Address: fmt.Sprintf("%d@example.com", userID), Subject: "Konu", Body: "Metin"}
}

func keyOf(campaignID pgtype.UUID, m Message) string {
	return fmt.Sprintf("%s:%s:%d", campaignID, m.Channel, m.UserID)
}

func newQueue(t *testing.T, pool *pgxpool.Pool) *Queue {
	t.Helper()
	queue, err := NewQueue(pool)
	if err != nil {
		t.Fatalf("NewQueue: %v", err)
	}
	return queue
}

func newCampaign(t *testing.T, pool *pgxpool.Pool) (id pgtype.UUID) {
	t.Helper()
	err := pool.QueryRow(t.Context(), `insert into campaigns (brief, rule, channels)
		values ('brief', '{"all_users":true,"conditions":[]}', '{sms,email}') returning id`).Scan(&id)
	if err != nil {
		t.Fatalf("insert campaign: %v", err)
	}
	return id
}

// addUser adds a user who agrees to both channels.
func addUser(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	_, err := pool.Exec(t.Context(), "insert into users values ($1, '', 'Van')", id)
	if err == nil {
		_, err = pool.Exec(t.Context(), "insert into contacts values ($1, 'sms', $2, true), ($1, 'email', $3, true)",
			id, sms(id).Address, email(id).Address)
	}
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
}

func add(t *testing.T, pool *pgxpool.Pool, campaignID pgtype.UUID, messages ...Message) {
	t.Helper()
	queue := newQueue(t, pool)
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		return queue.Add(t.Context(), tx, campaignID, messages)
	})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
}

func status(t *testing.T, pool *pgxpool.Pool, key string) (status string) {
	t.Helper()
	err := pool.QueryRow(t.Context(), "select status from messages where idempotency_key = $1", key).Scan(&status)
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	return status
}

func waitUntilFinished(t *testing.T, pool *pgxpool.Pool, campaignID pgtype.UUID) []Progress {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		progress, err := ReadProgress(t.Context(), pool, campaignID.String())
		if err != nil {
			t.Fatalf("ReadProgress: %v", err)
		}
		if Finished(progress) {
			return progress
		}
		if time.Now().After(deadline) {
			t.Fatalf("messages are still waiting: %+v", progress)
		}
	}
}
