package campaign

import (
	"context"
	"errors"
	"iter"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/content"
	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/segment"
	"smartcampaign/internal/sending"
)

var (
	texts = content.Content{SMS: "Selam {{first_name}}", EmailSubject: "{{first_name}}!", EmailBody: "Merhaba {{first_name}}"}
	seen  = Approval{Counts: segment.Counts{SMS: 3, Email: 2}, Content: texts}
)

// newCampaign saves a campaign for everyone in Van. Users 2 and 3 share a phone
// number. User 1, in Ankara, shares it too but is not in the audience.
func newCampaign(t *testing.T) (pool *pgxpool.Pool, id string) {
	t.Helper()
	pool = dbtest.New(t)
	_, err := pool.Exec(t.Context(), `
		insert into users values (1, 'Can', 'Ankara'), (2, 'Ece', 'Van'), (3, 'Efe', 'Van'), (4, '', 'Van'), (5, 'Gül', 'Van');
		insert into contacts values
			(1, 'sms', '+905000000002', true),
			(2, 'sms', '+905000000002', true), (2, 'email', '2@example.com', true),
			(3, 'sms', '+905000000002', true), (3, 'email', '3@example.com', false),
			(4, 'sms', '+905000000004', true), (4, 'email', '4@example.com', true),
			(5, 'sms', '+905000000005', true);`)
	if err != nil {
		t.Fatalf("insert users: %v", err)
	}
	created, err := Create(t.Context(), pool, llm.Mock{}, "Van'daki kullanıcılara yaz")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Counts != seen.Counts {
		t.Fatalf("counts = %+v, want %+v", created.Counts, seen.Counts)
	}
	return pool, created.ID
}

func newQueue(t *testing.T, pool *pgxpool.Pool) *sending.Queue {
	t.Helper()
	queue, err := sending.NewQueue(pool)
	if err != nil {
		t.Fatalf("NewQueue: %v", err)
	}
	return queue
}

type message struct {
	UserID                               int64
	Channel, Address, Key, Subject, Body string
}

func messages(t *testing.T, pool *pgxpool.Pool) []message {
	t.Helper()
	rows, err := pool.Query(t.Context(), `select user_id, channel, address, idempotency_key, subject, body
		from messages where status = 'pending' order by channel desc, user_id`)
	if err != nil {
		t.Fatalf("query messages: %v", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[message])
	if err != nil {
		t.Fatalf("read messages: %v", err)
	}
	return found
}

func expectDraft(t *testing.T, pool *pgxpool.Pool, id string) {
	t.Helper()
	var draft bool
	if err := pool.QueryRow(t.Context(), "select approved_at is null from campaigns where id = $1", id).Scan(&draft); err != nil {
		t.Fatalf("read campaign: %v", err)
	}
	if !draft {
		t.Error("the campaign is approved")
	}
	if found := messages(t, pool); len(found) > 0 {
		t.Errorf("%d messages were written", len(found))
	}
	if queued := jobs(t, pool); queued > 0 {
		t.Errorf("%d messages were queued", queued)
	}
}

func jobs(t *testing.T, pool *pgxpool.Pool) (jobs int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), "select count(*) from river_job").Scan(&jobs); err != nil {
		t.Fatalf("count jobs: %v", err)
	}
	return jobs
}

func TestApproveFreezesAudienceAndText(t *testing.T) {
	pool, id := newCampaign(t)

	if err := Approve(t.Context(), pool, newQueue(t, pool), id, seen); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	want := []message{
		{2, "sms", "+905000000002", id + ":sms:2", "", "Selam Ece"},
		{4, "sms", "+905000000004", id + ":sms:4", "", "Selam Değerli müşterimiz"},
		{5, "sms", "+905000000005", id + ":sms:5", "", "Selam Gül"},
		{2, "email", "2@example.com", id + ":email:2", "Ece!", "Merhaba Ece"},
		{4, "email", "4@example.com", id + ":email:4", "Değerli müşterimiz!", "Merhaba Değerli müşterimiz"},
	}
	if got := messages(t, pool); !slices.Equal(got, want) {
		t.Errorf("messages = %+v\nwant       %+v", got, want)
	}
}

func TestApproveAsksAgainWhenAudienceChanged(t *testing.T) {
	pool, id := newCampaign(t)
	// This also takes the shared address from user 2.
	if _, err := pool.Exec(t.Context(), "update contacts set consent = false where user_id = 3"); err != nil {
		t.Fatalf("withdraw consent: %v", err)
	}

	err := Approve(t.Context(), pool, newQueue(t, pool), id, seen)

	var changed *AudienceChangedError
	if !errors.As(err, &changed) {
		t.Fatalf("Approve returned %v, want an AudienceChangedError", err)
	}
	if want := (segment.Counts{SMS: 2, Email: 2}); changed.Counts != want {
		t.Errorf("new counts = %+v, want %+v", changed.Counts, want)
	}
	expectDraft(t, pool, id)

	if err := Approve(t.Context(), pool, newQueue(t, pool), id, Approval{changed.Counts, texts}); err != nil {
		t.Fatalf("Approve with the new number: %v", err)
	}
	if got := len(messages(t, pool)); got != 4 {
		t.Errorf("%d messages were written, want 4", got)
	}
}

func TestApproveUsesOnlySelectedChannels(t *testing.T) {
	pool, id := newCampaign(t)
	if _, err := pool.Exec(t.Context(), "update campaigns set channels = '{email}' where id = $1", id); err != nil {
		t.Fatalf("change channels: %v", err)
	}

	// The screen knows the number for SMS too, although it does not show it.
	if err := Approve(t.Context(), pool, newQueue(t, pool), id, seen); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	for _, m := range messages(t, pool) {
		if m.Channel != "email" {
			t.Errorf("message for %s on the channel %s", m.Address, m.Channel)
		}
	}
}

func TestConcurrentApprovalsWriteMessagesOnce(t *testing.T) {
	pool, id := newCampaign(t)

	const requests = 8
	results := make(chan error, requests)
	for range requests {
		go func() { results <- Approve(t.Context(), pool, newQueue(t, pool), id, seen) }()
	}
	for range requests {
		if err := <-results; err != nil {
			t.Errorf("Approve: %v", err)
		}
	}

	if got := len(messages(t, pool)); got != 5 {
		t.Errorf("%d messages were written, want 5", got)
	}
	if got := jobs(t, pool); got != 5 {
		t.Errorf("%d messages were queued, want 5", got)
	}
}

func TestApproveRefuses(t *testing.T) {
	tests := map[string]struct {
		prepare  string
		approval Approval
		want     error
	}{
		"a text with a problem": {"", Approval{seen.Counts, content.Content{SMS: "Selam", EmailBody: "Metin"}}, ErrInvalidContent},
		"an empty audience":     {"update contacts set consent = false", Approval{Content: texts}, ErrEmptyAudience},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pool, id := newCampaign(t)
			if _, err := pool.Exec(t.Context(), tt.prepare); err != nil {
				t.Fatalf("prepare: %v", err)
			}
			if err := Approve(t.Context(), pool, newQueue(t, pool), id, tt.approval); !errors.Is(err, tt.want) {
				t.Errorf("Approve returned %v, want %v", err, tt.want)
			}
			expectDraft(t, pool, id)
		})
	}
}

// An approved campaign without all of its messages would look finished while
// people are missing.
func TestApproveWritesAllOrNothing(t *testing.T) {
	pool, id := newCampaign(t)
	if _, err := pool.Exec(t.Context(), "alter table messages add check (user_id <> 5)"); err != nil {
		t.Fatalf("add constraint: %v", err)
	}

	if err := Approve(t.Context(), pool, newQueue(t, pool), id, seen); err == nil {
		t.Fatal("Approve succeeded although a message could not be written")
	}
	expectDraft(t, pool, id)
}

func TestApprovedTextIsFinal(t *testing.T) {
	pool, id := newCampaign(t)
	if err := Approve(t.Context(), pool, newQueue(t, pool), id, seen); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	other := content.Content{SMS: "Başka", EmailSubject: "Başka", EmailBody: "Başka"}

	if _, err := SaveContent(t.Context(), pool, id, other); !errors.Is(err, ErrApproved) {
		t.Errorf("SaveContent returned %v, want %v", err, ErrApproved)
	}
	if _, err := WriteContent(t.Context(), pool, unusedModel{t}, id, func(content.Content) {}); !errors.Is(err, ErrApproved) {
		t.Errorf("WriteContent returned %v, want %v", err, ErrApproved)
	}
	if err := Approve(t.Context(), pool, newQueue(t, pool), id, Approval{seen.Counts, other}); !errors.Is(err, ErrApproved) {
		t.Errorf("Approve with another text returned %v, want %v", err, ErrApproved)
	}
	d, err := loadDraft(t.Context(), pool, id, noLock)
	if err != nil {
		t.Fatalf("load campaign: %v", err)
	}
	if d.content != texts {
		t.Errorf("content = %+v, want %+v", d.content, texts)
	}
}

type unusedModel struct{ t *testing.T }

func (m unusedModel) ReadBrief(context.Context, string) ([]byte, error) {
	m.t.Error("the model was asked to read a brief")
	return nil, nil
}

func (m unusedModel) WriteContent(context.Context, llm.ContentRequest) iter.Seq2[string, error] {
	m.t.Error("the model was asked to write texts")
	return func(func(string, error) bool) {}
}
