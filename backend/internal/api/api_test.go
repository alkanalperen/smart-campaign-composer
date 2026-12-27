package api

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/llm"
)

// fakeModel answers every brief with the same text or error.
type fakeModel struct {
	answer string
	err    error
}

func (m fakeModel) ReadBrief(context.Context, string) ([]byte, error) {
	return []byte(m.answer), m.err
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

	response := post(t, pool, llm.Mock{}, `{"brief":"  Van'daki kullanıcılara yaz  "}`)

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
		"an empty brief": {`{"brief":" \n "}`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_brief"}`},
		"a brief that is too long": {`{"brief":"` + strings.Repeat("ş", 1001) + `"}`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_brief"}`},
		"a brief with a NUL character": {`{"brief":"Van'daki\u0000 kullanıcılara yaz"}`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_brief"}`},
		"a body that is not JSON": {`brief`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_request"}`},
		"a body that is too large": {`{"brief":"` + strings.Repeat(" ", maxBodyBytes) + `Van"}`, llm.Mock{},
			http.StatusBadRequest, `{"error":"invalid_request"}`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pool := dbtest.New(t)

			response := post(t, pool, tt.model, tt.body)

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

func TestSettingsReportMockLLM(t *testing.T) {
	for want, model := range map[string]llm.Model{
		`{"mock_llm":true}`:  llm.Mock{},
		`{"mock_llm":false}`: fakeModel{},
	} {
		response := httptest.NewRecorder()
		New(nil, model).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
		if got := response.Body.String(); got != want {
			t.Errorf("settings = %s, want %s", got, want)
		}
	}
}

func post(t *testing.T, pool *pgxpool.Pool, model llm.Model, body string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/campaigns", strings.NewReader(body))
	New(pool, model).ServeHTTP(response, request)
	return response
}
