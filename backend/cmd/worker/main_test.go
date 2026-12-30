package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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

// Each of the three workers could keep the limit alone and still break it together
// with the others: they would send 285 messages per second. This test does not run
// in parallel with the others, because it measures times. A loaded machine still
// lets some messages arrive closer together than they were sent, so the busiest
// second may exceed the limit by a little. TestWorkersShareTheSlots is exact.
func TestWorkersKeepTheRateLimitTogether(t *testing.T) {
	const allowed, tolerated = 100, 110 // Messages per second and channel.

	b := newBackend(t, reliable)
	campaign := b.createCampaign(t)
	if response := b.approve(campaign); response.Code != http.StatusNoContent {
		t.Fatalf("approve: %d %s", response.Code, response.Body)
	}
	workers := b.startWorkers(t, 3)
	b.waitUntilSent(t, campaign)

	for _, channel := range []contact.Channel{contact.SMS, contact.Email} {
		arrivals := b.arrivals[channel]
		slices.SortFunc(arrivals, time.Time.Compare)
		busiest := 0
		for i, first := range arrivals {
			end, _ := slices.BinarySearchFunc(arrivals, first.Add(time.Second), time.Time.Compare)
			busiest = max(busiest, end-i)
		}
		last := len(arrivals) - 1
		average := float64(last) / arrivals[last].Sub(arrivals[0]).Seconds()
		t.Logf("%s: %d in the busiest second, %.1f on average", channel, busiest, average)
		if busiest > tolerated {
			t.Errorf("%s: %d messages in the busiest second, want at most %d", channel, busiest, tolerated)
		}
		// How far the average stays below the limit depends on the machine.
		if average > allowed {
			t.Errorf("%s: %.1f messages per second on average, want at most %d", channel, average, allowed)
		}
	}
	for _, worker := range workers {
		stop(t, worker)
	}
}

// All workers leave a busy channel alone, not only the one that got the 429. The
// other channel goes on, and waiting costs no attempt.
func TestBusyProviderPausesOneChannel(t *testing.T) {
	t.Parallel()
	const pause = 2 * time.Second
	const atOnce = 3 * 20 // How many messages of a channel three workers can send at once.

	var mu sync.Mutex
	var texts, refused int
	var busyUntil time.Time
	b := newBackend(t, func(m mockprovider.Message) (behavior mockprovider.Behavior) {
		if m.Channel != contact.SMS {
			return behavior
		}
		mu.Lock()
		defer mu.Unlock()
		if texts++; texts == 50 {
			busyUntil = time.Now().Add(pause)
		}
		if left := time.Until(busyUntil); left > 0 {
			refused++
			behavior = mockprovider.Behavior{Failure: mockprovider.Busy, BusyFor: left}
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
	// Requests that were already on their way get a 429 as well. How many there are
	// depends on the speed of the machine, but nobody asks again after a 429.
	if refused == 0 || refused > atOnce {
		t.Errorf("%d requests during the pause, want at most %d", refused, atOnce)
	}
	// Emails that were on their way arrive early in the pause, whatever happens.
	if !slices.ContainsFunc(b.arrivals[contact.Email], func(arrival time.Time) bool {
		return arrival.After(busyUntil.Add(-pause/2)) && arrival.Before(busyUntil)
	}) {
		t.Error("no email was sent while the other channel was paused")
	}
	var repeated int
	if err := b.pool.QueryRow(t.Context(), "select count(*) from river_job where attempt > 1").Scan(&repeated); err != nil || repeated > 0 {
		t.Errorf("%d messages lost an attempt, %v", repeated, err)
	}
	for _, worker := range workers {
		stop(t, worker)
	}
}

// While a channel is paused, hundreds of approved messages are waiting. Whoever
// withdraws their consent now must not get one of them.
func TestWithdrawnConsentStopsWaitingMessages(t *testing.T) {
	t.Parallel()
	var withdrawn atomic.Bool
	b := newBackend(t, func(m mockprovider.Message) (behavior mockprovider.Behavior) {
		if m.Channel == contact.SMS && !withdrawn.Load() {
			behavior = mockprovider.Behavior{Failure: mockprovider.Busy, BusyFor: time.Second}
		}
		return behavior
	})
	campaign := b.createCampaign(t)
	if response := b.approve(campaign); response.Code != http.StatusNoContent {
		t.Fatalf("approve: %d %s", response.Code, response.Body)
	}
	workers := b.startWorkers(t, 3)
	waitFor(t, "the pause", func() bool {
		var paused bool
		err := b.pool.QueryRow(t.Context(), "select paused_until > now() from send_slots where channel = 'sms'").Scan(&paused)
		return err == nil && paused
	})

	rows, _ := b.pool.Query(t.Context(), "select user_id, address from messages where channel = 'sms' order by id desc limit 20")
	refusing, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
		UserID  int64
		Address string
	}])
	if err != nil || len(refusing) != 20 {
		t.Fatalf("read 20 waiting messages: %d, %v", len(refusing), err)
	}
	for _, user := range refusing {
		path := fmt.Sprintf("/api/users/%d/consents/sms", user.UserID)
		if response := b.request(http.MethodPut, path, `{"consent":false}`); response.Code != http.StatusNoContent {
			t.Fatalf("withdraw consent: %d %s", response.Code, response.Body)
		}
	}
	// A request that was already on its way when its user refused gets a 429 as well.
	time.Sleep(time.Second)
	withdrawn.Store(true)
	waitFor(t, "the end of the campaign", func() bool { return sending.Finished(b.progress(t, campaign)) })

	want := []sending.Progress{
		{Channel: contact.SMS, Sent: campaign.Counts.SMS - len(refusing), Skipped: len(refusing)},
		{Channel: contact.Email, Sent: campaign.Counts.Email},
	}
	if got := b.progress(t, campaign); !slices.Equal(got, want) {
		t.Errorf("progress = %+v, want %+v", got, want)
	}
	for _, m := range b.received.Messages() {
		for _, user := range refusing {
			if m.To == user.Address {
				t.Errorf("user %d got a message after withdrawing the consent", user.UserID)
			}
		}
	}
	for _, worker := range workers {
		stop(t, worker)
	}
}

// Each worker answers for itself: whether it reaches the database, and what became of
// its requests.
func TestWorkerReportsHealthAndMetrics(t *testing.T) {
	t.Parallel()
	var requests atomic.Int64
	b := newBackend(t, func(mockprovider.Message) mockprovider.Behavior {
		switch requests.Add(1) {
		case 1:
			return mockprovider.Behavior{Failure: mockprovider.ServerError}
		case 2:
			return mockprovider.Behavior{Failure: mockprovider.LostAnswer}
		case 3:
			return mockprovider.Behavior{Failure: mockprovider.Busy, BusyFor: time.Second}
		}
		return mockprovider.Behavior{}
	})
	campaign := b.createCampaign(t)
	if response := b.approve(campaign); response.Code != http.StatusNoContent {
		t.Fatalf("approve: %d %s", response.Code, response.Body)
	}
	provider := httptest.NewServer(b.received.Handler())
	t.Cleanup(provider.Close)
	address := freeAddress(t)
	startWorker(t, b.pool, provider.URL, "LISTEN_ADDR="+address)
	get := func(path string) (code int, body string) {
		response, err := http.Get("http://" + address + path)
		if err != nil {
			return 0, err.Error()
		}
		defer response.Body.Close()
		read, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(read)
	}
	b.waitUntilSent(t, campaign)

	if code, body := get("/healthz"); code != http.StatusOK {
		t.Errorf("health = %d %s", code, body)
	}
	_, metrics := get("/metrics")
	got := map[string]int{}
	for _, match := range regexp.MustCompile(`(?m)^campaign_provider_request_duration_seconds_count\{channel="\w+",outcome="(\w+)"\} (\d+)$`).FindAllStringSubmatch(metrics, -1) {
		count, _ := strconv.Atoi(match[2])
		got[match[1]] += count
	}
	if want := map[string]int{"accepted": campaign.total(), "unclear": 2, "busy": 1}; !maps.Equal(got, want) {
		t.Errorf("requests = %v, want %v", got, want)
	}

	admin, err := pgx.Connect(t.Context(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { admin.Close(context.Background()) })
	name := b.pool.Config().ConnConfig.Database
	if _, err := admin.Exec(t.Context(), "alter database "+name+" allow_connections false"); err != nil {
		t.Fatalf("lock the database: %v", err)
	}
	if _, err := admin.Exec(t.Context(), "select pg_terminate_backend(pid) from pg_stat_activity where datname = $1", name); err != nil {
		t.Fatalf("cut the connections: %v", err)
	}
	waitFor(t, "an unhealthy worker", func() bool {
		code, _ := get("/healthz")
		return code == http.StatusServiceUnavailable
	})
}

// Otherwise it would send messages, and nobody could watch it.
func TestWorkerStopsWithoutItsAddress(t *testing.T) {
	t.Parallel()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer taken.Close()

	worker := startWorker(t, dbtest.New(t), "http://127.0.0.1:1", "LISTEN_ADDR="+taken.Addr().String())
	defer time.AfterFunc(20*time.Second, func() { _ = worker.Process.Kill() }).Stop()
	_ = worker.Wait()

	if code := worker.ProcessState.ExitCode(); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find a free address: %v", err)
	}
	defer listener.Close()
	return listener.Addr().String()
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

	mu       sync.Mutex
	arrivals map[contact.Channel][]time.Time // The times of all requests.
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
		arrivals: map[contact.Channel][]time.Time{},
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
			arrival := time.Now()
			first.Do(func() {
				if missing.Add(-1) == 0 {
					close(complete)
				}
			})
			// The server notices a lost connection only after the body was read.
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			var message mockprovider.Message
			_ = json.Unmarshal(body, &message)
			b.mu.Lock()
			b.arrivals[message.Channel] = append(b.arrivals[message.Channel], arrival)
			b.mu.Unlock()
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
	response := b.request(http.MethodPost, "/api/campaigns", brief)
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || response.Code != http.StatusCreated {
		t.Fatalf("create the campaign: %d %s, %v", response.Code, response.Body, err)
	}
	if created.Counts.SMS < 100 || created.Counts.Email < 100 {
		t.Fatalf("the campaign reaches only %+v", created.Counts)
	}
	return created
}

func (b *backend) approve(c campaign) *httptest.ResponseRecorder {
	return b.request(http.MethodPost, "/api/campaigns/"+c.ID+"/approval", fmt.Sprintf(`{"counts":{"sms":%d,"email":%d},
		"content":{"sms":"Selam {{first_name}}","email_subject":"Selam","email_body":"Merhaba {{first_name}}"}}`,
		c.Counts.SMS, c.Counts.Email))
}

func (b *backend) request(method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	b.api.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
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

func startWorker(t *testing.T, pool *pgxpool.Pool, providerURL string, settings ...string) *exec.Cmd {
	t.Helper()
	worker := exec.Command(os.Args[0])
	database := dbtest.URL(t, pool) + "?application_name=" + workerName
	// All workers of the tests run on one machine, so they cannot use the same port.
	worker.Env = append(os.Environ(), "RUN_AS_WORKER=1", "DATABASE_URL="+database, "PROVIDER_URL="+providerURL, "LISTEN_ADDR=127.0.0.1:0")
	worker.Env = append(worker.Env, settings...)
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
