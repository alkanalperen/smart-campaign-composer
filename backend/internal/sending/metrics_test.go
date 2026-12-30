package sending

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/metrics"
)

func TestCollectorCountsMessagesInTheDatabase(t *testing.T) {
	pool := dbtest.New(t)
	registry := prometheus.NewPedanticRegistry()
	registry.MustRegister(NewCollector(pool))
	// A number that is missing has to mean a failure, so the zeros are there as well.
	if got := scrape(t, registry); strings.Count(got, " 0\n") != 12 {
		t.Errorf("without messages, the metrics are %s", got)
	}

	campaignID, other := newCampaign(t, pool), newCampaign(t, pool)
	for user := range int64(6) {
		addUser(t, pool, user+1)
	}
	add(t, pool, campaignID, sms(1), sms(2), sms(3), sms(4), sms(5), sms(6), email(1))
	add(t, pool, other, sms(1))
	_, err := pool.Exec(t.Context(), `
		update messages set status = (array['pending', 'sent', 'sent', 'skipped', 'unknown', 'failed'])[user_id] where channel = 'sms';
		update send_slots set paused_until = clock_timestamp() + interval '100 seconds' where channel = 'email'`)
	if err != nil {
		t.Fatalf("change the messages: %v", err)
	}

	got := scrape(t, registry)

	const want = `campaign_channel_pause_seconds{channel="email"} 9x
campaign_channel_pause_seconds{channel="sms"} 0
campaign_messages{channel="email",status="failed"} 0
campaign_messages{channel="email",status="pending"} 1
campaign_messages{channel="email",status="sent"} 0
campaign_messages{channel="email",status="skipped"} 0
campaign_messages{channel="email",status="unknown"} 0
campaign_messages{channel="sms",status="failed"} 1
campaign_messages{channel="sms",status="pending"} 2
campaign_messages{channel="sms",status="sent"} 2
campaign_messages{channel="sms",status="skipped"} 1
campaign_messages{channel="sms",status="unknown"} 1
`
	if got = regexp.MustCompile(`"} 9\d(\.\d+)?\n`).ReplaceAllString(got, "\"} 9x\n"); got != want {
		t.Errorf("metrics = %s\nwant %s", got, want)
	}

	// The workers ignore such a pause: the clock was set back (decision 8).
	if _, err := pool.Exec(t.Context(), "update send_slots set paused_until = clock_timestamp() + interval '2 hours'"); err != nil {
		t.Fatalf("set the clock back: %v", err)
	}
	if got := scrape(t, registry); strings.Count(got, "campaign_channel_pause_seconds") != 2 || strings.Count(got, "pause_seconds{channel=\"sms\"} 0\n") != 1 {
		t.Errorf("after the clock was set back, the metrics are %s", got)
	}

	pool.Close()
	if _, err := registry.Gather(); err == nil {
		t.Error("without a database, the numbers are missing without an error")
	}
}

// A database that does not answer must not hold up the other metrics.
func TestCollectorGivesUpWaiting(t *testing.T) {
	pool := dbtest.New(t)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(t.Context(), "lock table messages"); err != nil {
		t.Fatalf("lock the messages: %v", err)
	}
	registry := prometheus.NewRegistry()
	registry.MustRegister(collector{pool, 50 * time.Millisecond})
	result := make(chan error, 1)

	go func() {
		_, err := registry.Gather()
		result <- err
	}()

	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Gather returned %v, want %v", err, context.DeadlineExceeded)
		}
	case <-time.After(10 * time.Second):
		t.Error("Gather still waits for the database")
	}
}

// scrape returns the metrics without their descriptions.
func scrape(t *testing.T, gatherer prometheus.Gatherer) (lines string) {
	t.Helper()
	response := httptest.NewRecorder()
	metrics.Handler(gatherer).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for line := range strings.Lines(response.Body.String()) {
		if !strings.HasPrefix(line, "#") {
			lines += line
		}
	}
	return lines
}
