package api

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/campaign"
	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/llm"
	"smartcampaign/internal/sending"
)

// fakeModel answers every brief with the same text or error.
type fakeModel struct {
	answer string
	err    error
}

func (m fakeModel) ReadBrief(context.Context, string) ([]byte, error) {
	return []byte(m.answer), m.err
}

func (m fakeModel) WriteContent(context.Context, llm.ContentRequest) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		if m.answer == "" || yield(m.answer, nil) {
			yield("", m.err)
		}
	}
}

func TestCreateCampaign(t *testing.T) {
	pool := dbtest.New(t)
	_, err := pool.Exec(t.Context(), `
		insert into users values (1, '', 'Van'), (2, '', 'Van'), (3, '', 'Ankara');
		insert into contacts select id, 'sms', '+90500000000' || id, true from users;
		insert into contacts select id, 'email', id || '@example.com', id <> 2 from users;`)
	if err != nil {
		t.Fatalf("insert users: %v", err)
	}

	response := call(t, pool, llm.Mock{}, http.MethodPost, "/api/campaigns", `{"brief":"  Van'daki kullanıcılara yaz  "}`)

	if response.Code != http.StatusCreated {
		t.Fatalf("code = %d, body = %s", response.Code, response.Body)
	}
	var created struct{ ID string }
	if err := json.Unmarshal(response.Body.Bytes(), &created, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("read response: %v", err)
	}
	const rule = `{"all_users":false,"conditions":[{"field":"city","operator":"in","value":["Van"]}]}`
	want := `{"id":"` + created.ID + `","rule":` + rule + `,"channels":["sms","email"],"counts":{"sms":2,"email":1}}`
	if got := response.Body.String(); got != want {
		t.Errorf("body = %s\nwant   %s", got, want)
	}

	var saved bool
	err = pool.QueryRow(t.Context(), `select exists (select from campaigns
		where id = $1 and brief = $2 and rule = $3 and channels = '{sms,email}')`,
		created.ID, "Van'daki kullanıcılara yaz", rule).Scan(&saved)
	if err != nil {
		t.Fatalf("find campaign: %v", err)
	}
	if !saved {
		t.Error("the campaign was not saved as returned")
	}
}

// None of these may leave a campaign behind, because a saved campaign can be
// approved.
func TestCreateCampaignRefuses(t *testing.T) {
	const brief = `{"brief":"Van'daki kullanıcılara yaz"}`

	tests := map[string]struct {
		body     string
		model    llm.Model
		wantCode int
		wantBody string
	}{
		"a request that does not fit": {`{"brief":"Van'daki VIP kullanıcılara yaz"}`, llm.Mock{},
			http.StatusUnprocessableEntity, `"unsupported":["VIP müşteri koşulu"]`},
		"an answer that is not a valid rule": {brief, fakeModel{answer: `{"rule":{"conditions":[]},"channels":["sms"],"unsupported":[]}`},
			http.StatusBadGateway, `{"error":"llm_failed"}`},
		"a failing model": {brief, fakeModel{err: errors.New("secret detail")},
			http.StatusBadGateway, `{"error":"llm_failed"}`},
		"a model that does not answer": {brief, fakeModel{err: fmt.Errorf("%w: secret detail", llm.ErrUnavailable)},
			http.StatusBadGateway, `{"error":"llm_unavailable"}`},
		"an empty brief": {`{"brief":" \n "}`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_brief"}`},
		"a brief that is too long": {`{"brief":"` + strings.Repeat("ş", 1001) + `"}`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_brief"}`},
		"a brief that shows nothing": {`{"brief":"\u200b\u0000"}`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_brief"}`},
		"a body that is not JSON": {`brief`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_request"}`},
		"a body that is too large": {`{"brief":"` + strings.Repeat(" ", maxBodyBytes) + `Van"}`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_request"}`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pool := dbtest.New(t)

			response := call(t, pool, tt.model, http.MethodPost, "/api/campaigns", tt.body)

			if response.Code != tt.wantCode {
				t.Errorf("code = %d, want %d", response.Code, tt.wantCode)
			}
			if got := response.Body.String(); !strings.Contains(got, tt.wantBody) {
				t.Errorf("body = %s, want it to contain %s", got, tt.wantBody)
			}
			var campaigns int
			if err := pool.QueryRow(t.Context(), "select count(*) from campaigns").Scan(&campaigns); err != nil {
				t.Fatalf("count campaigns: %v", err)
			}
			if campaigns != 0 {
				t.Errorf("%d campaigns were saved", campaigns)
			}
		})
	}
}

// Every website that the marketer visits can send requests to this API, and a brief
// costs money. Old browsers, and all of them without HTTPS, name only the origin.
func TestOtherWebsitesCannotStartCampaigns(t *testing.T) {
	const refused, accepted = http.StatusForbidden, http.StatusCreated
	pool := dbtest.New(t)
	tests := map[string]struct {
		site, origin string
		want         int
	}{
		"our page":                      {"same-origin", "http://localhost:8080", accepted},
		"our page without HTTPS":        {"", "http://localhost:8080", accepted},
		"no browser":                    {"", "", accepted},
		"another website":               {"cross-site", "https://example.com", refused},
		"another website without HTTPS": {"", "http://example.com", refused},
		"another port of the same host": {"same-site", "http://localhost:3000", refused},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			// A form can send this content type without asking the API first.
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/campaigns", strings.NewReader(`{"brief":"Van'daki kullanıcılara yaz"}`))
			request.Host = "localhost:8080"
			request.Header.Set("Content-Type", "text/plain")
			if tt.site != "" {
				request.Header.Set("Sec-Fetch-Site", tt.site)
			}
			if tt.origin != "" {
				request.Header.Set("Origin", tt.origin)
			}
			response := httptest.NewRecorder()
			New(pool, nil, llm.Mock{}, nil).ServeHTTP(response, request)

			if response.Code != tt.want {
				t.Errorf("code = %d, want %d", response.Code, tt.want)
			}
			if got := response.Body.String(); tt.want == refused && got != `{"error":"other_origin"}` {
				t.Errorf("body = %s", got)
			}
		})
	}
}

func TestSettingsReportMockLLM(t *testing.T) {
	for want, model := range map[string]llm.Model{
		`{"mock_llm":true}`:  llm.Mock{},
		`{"mock_llm":false}`: fakeModel{},
	} {
		response := httptest.NewRecorder()
		New(nil, nil, model, nil).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
		if got := response.Body.String(); got != want {
			t.Errorf("settings = %s, want %s", got, want)
		}
	}
}

const (
	unknownID = "00000000-0000-0000-0000-000000000000"

	smsReview = `{"content":{"sms":"Selam {{first_name}}","email_subject":"","email_body":""},"problems":[],` +
		`"lengths":{"sms":24,"email_subject":0,"email_body":0},"previews":{` +
		`"named":{"sms":"Selam Ayşe","email_subject":"","email_body":""},` +
		`"unnamed":{"sms":"Selam Değerli müşterimiz","email_subject":"","email_body":""}}}`
)

func TestWriteContentStreamsAndSaves(t *testing.T) {
	pool := dbtest.New(t)
	id := insertCampaign(t, pool)

	response := call(t, pool, streamingModel{"{\"sms\":\"Selam ", "{{first_name}}\"}"}, http.MethodPost, "/api/campaigns/"+id+"/content", "")

	if got := response.Header().Get("Content-Type"); response.Code != http.StatusOK || got != "text/event-stream" {
		t.Errorf("code = %d, content type = %q", response.Code, got)
	}
	if got := response.Header().Get("X-Accel-Buffering"); got != "no" {
		t.Errorf("X-Accel-Buffering = %q, nginx would hold the events back", got)
	}
	if !response.Flushed {
		t.Error("the events were not flushed")
	}
	want := "event: text\ndata: {\"sms\":\"Selam \",\"email_subject\":\"\",\"email_body\":\"\"}\n\n" +
		"event: done\ndata: " + smsReview + "\n\n"
	if got := response.Body.String(); got != want {
		t.Errorf("body = %s\nwant   %s", got, want)
	}
	if got := savedSMS(t, pool, id); got != "Selam {{first_name}}" {
		t.Errorf("saved SMS = %q", got)
	}
}

func TestWriteContentReportsFailure(t *testing.T) {
	pool := dbtest.New(t)
	id := insertCampaign(t, pool)
	broken := errors.New("secret detail")

	tests := map[string]struct {
		id       string
		model    llm.Model
		wantCode int
		wantEnd  string
	}{
		"before the first text": {id, fakeModel{err: broken}, http.StatusBadGateway, `{"error":"llm_failed"}`},
		"after the first text":  {id, fakeModel{`{"sms":"Sel`, broken}, http.StatusOK, "event: error\ndata: {\"error\":\"llm_failed\"}\n\n"},
		"no answer":             {id, fakeModel{err: llm.ErrUnavailable}, http.StatusBadGateway, `{"error":"llm_unavailable"}`},
		"unknown campaign":      {unknownID, llm.Mock{}, http.StatusNotFound, `{"error":"not_found"}`},
		"id that is not a UUID": {"1", llm.Mock{}, http.StatusNotFound, `{"error":"not_found"}`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			response := call(t, pool, tt.model, http.MethodPost, "/api/campaigns/"+tt.id+"/content", "")
			if response.Code != tt.wantCode {
				t.Errorf("code = %d, want %d", response.Code, tt.wantCode)
			}
			if got := response.Body.String(); !strings.HasSuffix(got, tt.wantEnd) {
				t.Errorf("body = %s, want it to end with %s", got, tt.wantEnd)
			}
			if got := savedSMS(t, pool, id); got != "" {
				t.Errorf("SMS %q was saved", got)
			}
		})
	}
}

func TestSaveContent(t *testing.T) {
	pool := dbtest.New(t)
	id := insertCampaign(t, pool)

	// The campaign has no email, so its text is dropped.
	response := call(t, pool, nil, http.MethodPut, "/api/campaigns/"+id+"/content",
		`{"sms":" Selam {{first_name}} ","email_subject":"x","email_body":"y"}`)
	if got := response.Body.String(); response.Code != http.StatusOK || got != smsReview {
		t.Errorf("code = %d, body = %s\nwant %s", response.Code, got, smsReview)
	}

	// A text with a problem is saved as well, so that no edit is lost.
	response = call(t, pool, nil, http.MethodPut, "/api/campaigns/"+id+"/content", `{"sms":"Selam {{name}}"}`)
	if got := response.Body.String(); !strings.Contains(got, `"problems":[{"field":"sms","code":"unknown_variable"}]`) {
		t.Errorf("body = %s, want the unknown variable as a problem", got)
	}
	if got := savedSMS(t, pool, id); got != "Selam {{name}}" {
		t.Errorf("saved SMS = %q", got)
	}

	// The longest name in the user table counts, not only the fallback.
	if _, err := pool.Exec(t.Context(), "insert into users values (1, repeat('a', 160), 'Van')"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	response = call(t, pool, nil, http.MethodPut, "/api/campaigns/"+id+"/content", `{"sms":"{{first_name}}!"}`)
	if got := response.Body.String(); !strings.Contains(got, `"problems":[{"field":"sms","code":"too_long"}]`) {
		t.Errorf("body = %s, want a text that is too long", got)
	}
}

// Giving up a campaign cancels the model. That is not a failure of the model.
func TestExplainCancelledRequest(t *testing.T) {
	err := fmt.Errorf("%w: %w: %w", campaign.ErrModel, llm.ErrUnavailable, context.Canceled)
	if _, code := explain(err); code != "cancelled" {
		t.Errorf("code = %q, want cancelled", code)
	}
}

func TestApprove(t *testing.T) {
	pool := dbtest.New(t)
	_, err := pool.Exec(t.Context(), `insert into users values (1, 'Ayşe', 'Van');
		insert into contacts values (1, 'sms', '+905000000001', true)`)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	path := "/api/campaigns/" + insertCampaign(t, pool) + "/approval"

	steps := []struct {
		name, path, body string
		wantCode         int
		wantBody         string
	}{
		{"not JSON", path, `yes`, http.StatusBadRequest, `{"error":"invalid_request"}`},
		{"unknown campaign", "/api/campaigns/" + unknownID + "/approval", `{}`, http.StatusNotFound, `{"error":"not_found"}`},
		{"text with a problem", path, `{"counts":{"sms":1},"content":{"sms":"{{ad}}"}}`,
			http.StatusUnprocessableEntity, `{"error":"invalid_content"}`},
		{"another number", path, `{"counts":{"sms":2},"content":{"sms":"Selam"}}`,
			http.StatusConflict, `{"counts":{"sms":1,"email":0},"error":"audience_changed"}`},
		{"approved", path, `{"counts":{"sms":1},"content":{"sms":"Selam"}}`, http.StatusNoContent, ``},
		{"approved again", path, `{"counts":{"sms":1},"content":{"sms":"Selam"}}`, http.StatusNoContent, ``},
		{"another text afterwards", path, `{"counts":{"sms":1},"content":{"sms":"Merhaba"}}`,
			http.StatusConflict, `{"error":"already_approved"}`},
	}
	for _, step := range steps {
		response := call(t, pool, nil, http.MethodPost, step.path, step.body)
		if response.Code != step.wantCode {
			t.Errorf("%s: code = %d, want %d", step.name, response.Code, step.wantCode)
		}
		if got := response.Body.String(); !sameJSON(got, step.wantBody) {
			t.Errorf("%s: body = %s, want %s", step.name, got, step.wantBody)
		}
	}
}

// The page loads the campaign again after a reload.
func TestLoadCampaign(t *testing.T) {
	pool := dbtest.New(t)
	_, err := pool.Exec(t.Context(), `insert into users values (1, 'Ayşe', 'Van'), (2, 'Can', 'Van');
		insert into contacts values (1, 'sms', '+905000000001', true), (2, 'sms', '+905000000002', true)`)
	if err != nil {
		t.Fatalf("insert users: %v", err)
	}
	id := insertCampaign(t, pool)
	path := "/api/campaigns/" + id
	load := func() string {
		t.Helper()
		response := call(t, pool, nil, http.MethodGet, path, "")
		if response.Code != http.StatusOK {
			t.Fatalf("code = %d, body = %s", response.Code, response.Body)
		}
		return response.Body.String()
	}
	want := func(approved, counts, review string) string {
		return `{"id":"` + id + `","brief":"brief","rule":{"all_users":true,"conditions":[]},"channels":["sms"],` +
			`"approved":` + approved + `,"counts":` + counts + `,"review":` + review + `}`
	}

	if got, want := load(), want("false", `{"sms":2,"email":0}`, "null"); !sameJSON(got, want) {
		t.Errorf("without texts: %s\nwant           %s", got, want)
	}

	call(t, pool, nil, http.MethodPut, path+"/content", `{"sms":"Selam {{first_name}}"}`)
	if got, want := load(), want("false", `{"sms":2,"email":0}`, smsReview); !sameJSON(got, want) {
		t.Errorf("with texts: %s\nwant        %s", got, want)
	}

	call(t, pool, nil, http.MethodPost, path+"/approval", `{"counts":{"sms":2},"content":{"sms":"Selam {{first_name}}"}}`)
	// What was approved stays the same when a recipient withdraws consent later.
	_, err = pool.Exec(t.Context(), `update contacts set consent = false where user_id = 2;
		update messages set status = 'skipped' where user_id = 2`)
	if err != nil {
		t.Fatalf("withdraw consent: %v", err)
	}
	if got, want := load(), want("true", `{"sms":2,"email":0}`, smsReview); !sameJSON(got, want) {
		t.Errorf("approved: %s\nwant      %s", got, want)
	}

	for _, unknown := range []string{unknownID, "1"} {
		if response := call(t, pool, nil, http.MethodGet, "/api/campaigns/"+unknown, ""); response.Code != http.StatusNotFound {
			t.Errorf("%s: code = %d, want %d", unknown, response.Code, http.StatusNotFound)
		}
	}
}

func TestProgressStreamsUntilNothingIsWaiting(t *testing.T) {
	pool := dbtest.New(t)
	id := insertPendingMessage(t, pool)
	stream := openProgress(t, pool, id, nil)
	if got := stream.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("content type = %q", got)
	}
	events := bufio.NewReader(stream.Body)

	const (
		waiting = `[{"channel":"sms","pending":1,"sent":0,"skipped":0,"unknown":0,"failed":0}]`
		sent    = `[{"channel":"sms","pending":0,"sent":1,"skipped":0,"unknown":0,"failed":0}]`
	)
	if got := readEvent(t, events); got != "event: progress\ndata: "+waiting+"\n\n" {
		t.Errorf("first event = %q", got)
	}
	if _, err := pool.Exec(t.Context(), "update messages set status = 'sent'"); err != nil {
		t.Fatalf("finish message: %v", err)
	}

	// Events from before the update may still be on their way.
	last := ""
	for {
		event := readEvent(t, events)
		if event == "" {
			break
		}
		last = event
	}
	if last != "event: progress\ndata: "+sent+"\n\n" {
		t.Errorf("last event = %q", last)
	}
}

// An open dashboard would otherwise hold up the shutdown of the API.
func TestProgressEndsWhenServerStops(t *testing.T) {
	pool := dbtest.New(t)
	stopping := make(chan struct{})
	stream := openProgress(t, pool, insertPendingMessage(t, pool), stopping)
	events := bufio.NewReader(stream.Body)
	readEvent(t, events)

	close(stopping)

	for readEvent(t, events) != "" {
	}
}

func TestProgressOfUnknownCampaign(t *testing.T) {
	pool := dbtest.New(t)
	draft := insertCampaign(t, pool)
	for _, id := range []string{draft, unknownID, "1"} {
		response := call(t, pool, nil, http.MethodGet, "/api/campaigns/"+id+"/progress", "")
		if response.Code != http.StatusNotFound || response.Body.String() != `{"error":"not_found"}` {
			t.Errorf("%s: code = %d, body = %s", id, response.Code, response.Body)
		}
	}
}

func insertPendingMessage(t *testing.T, pool *pgxpool.Pool) (campaignID string) {
	t.Helper()
	campaignID = insertCampaign(t, pool)
	_, err := pool.Exec(t.Context(), "insert into users values (1, '', 'Van')")
	if err == nil {
		_, err = pool.Exec(t.Context(), `insert into messages (campaign_id, user_id, channel, address, idempotency_key, subject, body)
			values ($1, 1, 'sms', '+905000000001', 'key', '', 'Selam')`, campaignID)
	}
	if err != nil {
		t.Fatalf("insert message: %v", err)
	}
	return campaignID
}

// openProgress requests the progress over a real connection. If the server never
// ends the stream, reading from it fails after a while.
func openProgress(t *testing.T, pool *pgxpool.Pool, id string, stopping <-chan struct{}) *http.Response {
	t.Helper()
	server := httptest.NewServer(New(pool, nil, nil, stopping))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/campaigns/"+id+"/progress", nil)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("open progress: %v", err)
	}
	t.Cleanup(func() { response.Body.Close() })
	return response
}

// readEvent returns the next event, or nothing at the end of the stream.
func readEvent(t *testing.T, events *bufio.Reader) (event string) {
	t.Helper()
	for {
		line, err := events.ReadString('\n')
		if err == io.EOF && event == "" && line == "" {
			return ""
		}
		if err != nil {
			t.Fatalf("read event: %v", err)
		}
		event += line
		if line == "\n" {
			return event
		}
	}
}

// sameJSON ignores the order of keys.
func sameJSON(a, b string) bool {
	x, y := jsontext.Value(a), jsontext.Value(b)
	if a == "" || b == "" {
		return a == b
	}
	return x.Canonicalize() == nil && y.Canonicalize() == nil && string(x) == string(y)
}

func TestSaveContentRefuses(t *testing.T) {
	pool := dbtest.New(t)
	for name, tt := range map[string]struct {
		id, body string
		wantCode int
	}{
		"unknown campaign":        {unknownID, `{"sms":"a"}`, http.StatusNotFound},
		"a body that is not JSON": {insertCampaign(t, pool), `a`, http.StatusBadRequest},
	} {
		if response := call(t, pool, nil, http.MethodPut, "/api/campaigns/"+tt.id+"/content", tt.body); response.Code != tt.wantCode {
			t.Errorf("%s: code = %d, want %d", name, response.Code, tt.wantCode)
		}
	}
}

// streamingModel writes the content in the given pieces.
type streamingModel []string

func (streamingModel) ReadBrief(context.Context, string) ([]byte, error) { return nil, nil }

func (m streamingModel) WriteContent(context.Context, llm.ContentRequest) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		for _, piece := range m {
			if !yield(piece, nil) {
				return
			}
		}
	}
}

// insertCampaign adds a campaign that goes out by SMS only.
func insertCampaign(t *testing.T, pool *pgxpool.Pool) (id string) {
	t.Helper()
	err := pool.QueryRow(t.Context(), `insert into campaigns (brief, rule, channels)
		values ('brief', '{"all_users":true,"conditions":[]}', '{sms}') returning id::text`).Scan(&id)
	if err != nil {
		t.Fatalf("insert campaign: %v", err)
	}
	return id
}

func savedSMS(t *testing.T, pool *pgxpool.Pool, id string) (sms string) {
	t.Helper()
	err := pool.QueryRow(t.Context(), "select coalesce(content->>'sms', '') from campaigns where id = $1", id).Scan(&sms)
	if err != nil {
		t.Fatalf("read saved SMS: %v", err)
	}
	return sms
}

func TestSetConsent(t *testing.T) {
	pool := dbtest.New(t)
	_, err := pool.Exec(t.Context(), `insert into users values (1, '', 'Van'), (2, '', 'Van');
		insert into contacts values (1, 'sms', '+905000000001', true), (1, 'email', '1@example.com', true),
			(2, 'sms', '+905000000001', true)`)
	if err != nil {
		t.Fatalf("insert users: %v", err)
	}
	const before, after = "1 sms true, 1 email true, 2 sms true", "1 sms false, 1 email true, 2 sms true"

	steps := []struct {
		name, path, body string
		wantCode         int
		wantBody         string
		want             string // All consents after the request.
	}{
		{"not JSON", "/api/users/1/consents/sms", `no`, http.StatusBadRequest, `{"error":"invalid_request"}`, before},
		// Read as false, this would take away a consent that nobody withdrew.
		{"no answer", "/api/users/1/consents/sms", `{}`, http.StatusBadRequest, `{"error":"invalid_request"}`, before},
		{"unknown user", "/api/users/9/consents/sms", `{"consent":false}`, http.StatusNotFound, `{"error":"not_found"}`, before},
		{"user without an email address", "/api/users/2/consents/email", `{"consent":true}`, http.StatusNotFound, `{"error":"not_found"}`, before},
		{"unknown channel", "/api/users/1/consents/push", `{"consent":false}`, http.StatusNotFound, `{"error":"not_found"}`, before},
		// Postgres would refuse this text with an error of its own.
		{"channel that is not text", "/api/users/1/consents/%FF", `{"consent":false}`, http.StatusNotFound, `{"error":"not_found"}`, before},
		{"id that is not a number", "/api/users/x/consents/sms", `{"consent":false}`, http.StatusNotFound, `{"error":"not_found"}`, before},
		{"withdraw", "/api/users/1/consents/sms", `{"consent":false}`, http.StatusNoContent, ``, after},
		{"withdraw again", "/api/users/1/consents/sms", `{"consent":false}`, http.StatusNoContent, ``, after},
		{"agree again", "/api/users/1/consents/sms", `{"consent":true}`, http.StatusNoContent, ``, before},
	}
	for _, step := range steps {
		response := call(t, pool, nil, http.MethodPut, step.path, step.body)
		if got := response.Body.String(); response.Code != step.wantCode || got != step.wantBody {
			t.Errorf("%s: %d %s, want %d %s", step.name, response.Code, got, step.wantCode, step.wantBody)
		}
		var got string
		err := pool.QueryRow(t.Context(), "select string_agg(concat_ws(' ', user_id, channel, consent::text), ', ' order by user_id, channel desc) from contacts").Scan(&got)
		if err != nil {
			t.Fatalf("read consents: %v", err)
		}
		if got != step.want {
			t.Errorf("%s: consents = %s, want %s", step.name, got, step.want)
		}
	}
}

func call(t *testing.T, pool *pgxpool.Pool, model llm.Model, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	queue, err := sending.NewQueue(pool)
	if err != nil {
		t.Fatalf("NewQueue: %v", err)
	}
	New(pool, queue, model, nil).ServeHTTP(response, request)
	return response
}
