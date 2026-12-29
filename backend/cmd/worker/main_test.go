package main

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/api"
	"smartcampaign/internal/contact"
	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/mockprovider"
	"smartcampaign/internal/seed"
	"smartcampaign/internal/segment"
	"smartcampaign/internal/sending"
)

// TestMain turns the test binary into a worker if a test starts it as one. A
// process of its own can be killed in the middle of its work.
func TestMain(m *testing.M) {
	if os.Getenv("RUN_AS_WORKER") != "" {
		main()
		return
	}
	m.Run()
}

// Three workers are running when several windows approve the same campaign at the
// same time. In the seed data, some users share their addresses with others, and
// some of those refuse messages.
func TestEveryAddressGetsOneMessage(t *testing.T) {
	t.Parallel()
	const workers, windows = 3, 8

	b := newBackend(t, reliable)
	campaign := b.createCampaign(t)
	running := b.startWorkers(t, workers)

	codes := make(chan int, windows)
	for range windows {
		go func() { codes <- b.approve(campaign).Code }()
	}
	for range windows {
		if code := <-codes; code != http.StatusNoContent {
			t.Errorf("an approval answered %d, want %d", code, http.StatusNoContent)
		}
	}
	b.waitUntilSent(t, campaign)
	if again := b.approve(campaign); again.Code != http.StatusNoContent {
		t.Errorf("the approval after sending answered %d: %s", again.Code, again.Body)
	}
	b.waitUntilSent(t, campaign)

	b.checkOneMessagePerAddress(t, campaign)
	if got := b.requests.Load(); got != int64(campaign.total()) {
		t.Errorf("the provider got %d requests for %d messages", got, campaign.total())
	}
	// Users 1 and 2 share both addresses. 3 shares them with 4 and 5 with 6, who
	// refuse messages.
	texts := map[string]string{}
	for _, m := range b.received.Messages() {
		texts[m.To] = m.Body
	}
	for address, want := range map[string]string{
		"+905000000001": "Selam Ayşe", "user1@example.com": "Merhaba Ayşe",
		"+905000000003": "", "user3@example.com": "",
		"+905000000005": "", "user5@example.com": "",
	} {
		if texts[address] != want {
			t.Errorf("%s got %q, want %q", address, texts[address], want)
		}
	}
	for _, worker := range running {
		stop(t, worker)
	}
}

// A worker dies while it is sending. The provider has taken some of its messages,
// lost others, and the worker could not write down any of it. Two other workers have
// to repeat exactly these messages, and nobody may get one twice.
func TestCrashedWorkerLosesAndRepeatsNothing(t *testing.T) {
	t.Parallel()
	b := newBackend(t, reliable)
	campaign := b.createCampaign(t)
	if response := b.approve(campaign); response.Code != http.StatusNoContent {
		t.Fatalf("approve: %d %s", response.Code, response.Body)
	}

	var open, taken atomic.Int64
	unanswered := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if open.Add(1)%2 == 0 {
			b.received.Handler().ServeHTTP(httptest.NewRecorder(), r)
			taken.Add(1)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	t.Cleanup(unanswered.Close)
	crashing := startWorker(t, b.pool, unanswered.URL)
	waitFor(t, "messages on their way", func() bool { return taken.Load() >= 10 })
	if err := crashing.Process.Kill(); err != nil {
		t.Fatalf("kill the worker: %v", err)
	}
	_ = crashing.Wait()
	waitFor(t, "the end of its last queries", func() bool {
		var connections int
		err := b.pool.QueryRow(t.Context(), "select count(*) from pg_stat_activity where datname = current_database() and application_name = $1",
			workerName).Scan(&connections)
		return err == nil && connections == 0
	})
	if progress := b.progress(t, campaign); progress[0].Sent+progress[1].Sent > 0 {
		t.Fatalf("progress after the crash = %+v, want nothing sent", progress)
	}
	// Otherwise a message without another attempt would wrongly count as not sent.
	var keys []string
	for _, m := range b.received.Messages() {
		keys = append(keys, m.Key)
	}
	var noted int
	err := b.pool.QueryRow(t.Context(), "select count(*) from messages where maybe_delivered and idempotency_key = any($1)", keys).Scan(&noted)
	if err != nil || noted != len(keys) {
		t.Errorf("%d of %d delivered messages count as maybe delivered, %v", noted, len(keys), err)
	}

	// The messages belong to the dead worker for a minute, and so does its lead among
	// the workers for some seconds. Both are made older instead of waiting.
	_, err = b.pool.Exec(t.Context(), `
		update river_job set attempted_at = attempted_at - interval '61 seconds' where state = 'running';
		update river_leader set expires_at = now() - interval '1 second';`)
	if err != nil {
		t.Fatalf("let a minute pass: %v", err)
	}
	others := b.startWorkers(t, 2)
	b.waitUntilSent(t, campaign)

	b.checkOneMessagePerAddress(t, campaign)
	if got := b.requests.Load(); got != int64(campaign.total()) {
		t.Errorf("the other workers sent %d requests for %d messages", got, campaign.total())
	}
	for _, worker := range others {
		stop(t, worker)
	}
}

// A provider that breaks down gets the same message again. It may have taken it the
// first time, so only the key keeps people from getting it twice.
func TestFailuresOfTheProviderCauseNoSecondMessage(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	known, failures := map[string]bool{}, 0
	b := newBackend(t, func(m mockprovider.Message) (behavior mockprovider.Behavior) {
		mu.Lock()
		defer mu.Unlock()
		if !known[m.Key] {
			known[m.Key] = true
			// One third of the messages each: no failure, an error, a lost answer.
			behavior.Failure = []mockprovider.Failure{mockprovider.None, mockprovider.ServerError, mockprovider.LostAnswer}[len(known)%3]
		}
		if behavior.Failure != mockprovider.None {
			failures++
		}
		return behavior
	})
	campaign := b.createCampaign(t)
	if response := b.approve(campaign); response.Code != http.StatusNoContent {
		t.Fatalf("approve: %d %s", response.Code, response.Body)
	}
	workers := b.startWorkers(t, 3)
	b.waitUntilSent(t, campaign)

	b.checkOneMessagePerAddress(t, campaign)
	if got, want := b.requests.Load(), int64(campaign.total()+failures); got != want || failures < campaign.total()/2 {
		t.Errorf("the provider got %d requests with %d failures, want %d", got, failures, want)
	}
	for _, worker := range workers {
		stop(t, worker)
	}
}

func reliable(mockprovider.Message) mockprovider.Behavior {
	return mockprovider.Behavior{Latency: time.Millisecond}
}

// backend is everything around the workers: the database with the seed data, the
// API and a provider.
type backend struct {
	pool     *pgxpool.Pool
	api      http.Handler
	received *mockprovider.Provider
	requests atomic.Int64
}

func newBackend(t *testing.T, behave func(mockprovider.Message) mockprovider.Behavior) *backend {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := seed.Load(t.Context(), pool, time.Now()); err != nil {
		t.Fatalf("load the seed data: %v", err)
	}
	queue, err := sending.NewQueue(pool)
	if err != nil {
		t.Fatalf("NewQueue: %v", err)
	}
	return &backend{
		pool:     pool,
		api:      api.New(pool, queue, llm.Mock{}, nil),
		received: mockprovider.New(behave),
	}
}

// startWorkers starts several workers. The provider answers nobody before every
// worker has sent a message. One worker alone cannot hold all messages of a
// campaign, so all of them take part.
func (b *backend) startWorkers(t *testing.T, count int) []*exec.Cmd {
	t.Helper()
	var missing atomic.Int64
	missing.Store(int64(count))
	complete := make(chan struct{})
	workers := make([]*exec.Cmd, count)
	for i := range workers {
		var first sync.Once
		provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b.requests.Add(1)
			first.Do(func() {
				if missing.Add(-1) == 0 {
					close(complete)
				}
			})
			// The server notices a lost connection only after the body was read.
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			select {
			case <-complete:
				b.received.Handler().ServeHTTP(w, r)
			case <-r.Context().Done():
			}
		}))
		t.Cleanup(provider.Close)
		workers[i] = startWorker(t, b.pool, provider.URL)
	}
	return workers
}

type campaign struct {
	ID     string         `json:"id"`
	Counts segment.Counts `json:"counts"`
}

func (c campaign) total() int { return c.Counts.SMS + c.Counts.Email }

func (b *backend) createCampaign(t *testing.T) (created campaign) {
	t.Helper()
	const brief = `{"brief":"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara yaz"}`
	response := b.post("/api/campaigns", brief)
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || response.Code != http.StatusCreated {
		t.Fatalf("create the campaign: %d %s, %v", response.Code, response.Body, err)
	}
	if created.Counts.SMS < 100 || created.Counts.Email < 100 {
		t.Fatalf("the campaign reaches only %+v", created.Counts)
	}
	return created
}

func (b *backend) approve(c campaign) *httptest.ResponseRecorder {
	return b.post("/api/campaigns/"+c.ID+"/approval", fmt.Sprintf(`{"counts":{"sms":%d,"email":%d},
		"content":{"sms":"Selam {{first_name}}","email_subject":"Selam","email_body":"Merhaba {{first_name}}"}}`,
		c.Counts.SMS, c.Counts.Email))
}

func (b *backend) post(path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	b.api.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	return response
}

func (b *backend) progress(t *testing.T, c campaign) []sending.Progress {
	t.Helper()
	progress, err := sending.ReadProgress(t.Context(), b.pool, c.ID)
	if err != nil {
		t.Fatalf("ReadProgress: %v", err)
	}
	return progress
}

// waitUntilSent waits until no message is waiting and checks that all were sent.
func (b *backend) waitUntilSent(t *testing.T, c campaign) {
	t.Helper()
	waitFor(t, "the end of the campaign", func() bool { return sending.Finished(b.progress(t, c)) })
	want := []sending.Progress{{Channel: contact.SMS, Sent: c.Counts.SMS}, {Channel: contact.Email, Sent: c.Counts.Email}}
	if got := b.progress(t, c); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("progress = %+v, want %+v", got, want)
	}
}

// checkOneMessagePerAddress asks the provider, because only the provider knows what
// people really got.
func (b *backend) checkOneMessagePerAddress(t *testing.T, c campaign) {
	t.Helper()
	got := map[string]int{}
	var addresses []string
	for _, m := range b.received.Messages() {
		if got[m.To]++; got[m.To] == 2 {
			t.Errorf("%s got a second message", m.To)
		}
		addresses = append(addresses, m.To)
	}
	if len(got) != c.total() {
		t.Errorf("%d addresses got a message, want %d", len(got), c.total())
	}
	var refused int
	err := b.pool.QueryRow(t.Context(), "select count(*) from contacts where address = any($1) and not consent", addresses).Scan(&refused)
	if err != nil {
		t.Fatalf("read consents: %v", err)
	}
	if refused > 0 {
		t.Errorf("%d users who refuse messages have an address that got one", refused)
	}
}

// workerName is how the database knows the connections of a worker.
const workerName = "worker"

func startWorker(t *testing.T, pool *pgxpool.Pool, providerURL string) *exec.Cmd {
	t.Helper()
	worker := exec.Command(os.Args[0])
	database := dbtest.URL(t, pool) + "?application_name=" + workerName
	worker.Env = append(os.Environ(), "RUN_AS_WORKER=1", "DATABASE_URL="+database, "PROVIDER_URL="+providerURL)
	worker.Stdout, worker.Stderr = t.Output(), t.Output()
	if err := worker.Start(); err != nil {
		t.Fatalf("start a worker: %v", err)
	}
	t.Cleanup(func() {
		if worker.ProcessState == nil {
			_ = worker.Process.Kill()
			_ = worker.Wait()
		}
	})
	return worker
}

// stop asks a worker to stop, as Docker does.
func stop(t *testing.T, worker *exec.Cmd) {
	t.Helper()
	if err := worker.Process.Signal(syscall.SIGTERM); err != nil {
		t.Errorf("stop a worker: %v", err)
	}
	if err := worker.Wait(); err != nil {
		t.Errorf("a worker ended with: %v", err)
	}
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
	}
}
