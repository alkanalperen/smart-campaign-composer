package segment

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/db/dbtest"
	"smartcampaign/internal/seed"
)

const exampleBrief = `{"conditions":[
	{"field":"city","operator":"in","value":["İstanbul"]},
	{"field":"cart_add","operator":"in_last_days","value":30},
	{"field":"purchase","operator":"not_in_last_days","value":30}]}`

func TestAudienceOfEachOperator(t *testing.T) {
	pool := dbtest.New(t)
	_, err := pool.Exec(t.Context(), `
		insert into users values (1, '', 'İstanbul'), (2, '', 'Ankara'), (3, '', 'Van'), (4, '', 'Van');
		insert into contacts select id, 'email', id || '@example.com', true from users;
		insert into events (user_id, type, occurred_at) values
			(1, 'cart_add', now() - interval '29 days'),
			(2, 'cart_add', now() - interval '31 days'),
			(1, 'purchase', now() - interval '31 days'),
			(2, 'purchase', now() - interval '200 days'),
			(2, 'purchase', now() - interval '29 days');`)
	if err != nil {
		t.Fatalf("insert users: %v", err)
	}

	tests := map[string]struct {
		rule string
		want []int64
	}{
		"all users":             {`{"all_users":true}`, []int64{1, 2, 3, 4}},
		"in a city":             {`{"conditions":[{"field":"city","operator":"in","value":["Van"]}]}`, []int64{3, 4}},
		"in one of two cities":  {`{"conditions":[{"field":"city","operator":"in","value":["İstanbul","Ankara"]}]}`, []int64{1, 2}},
		"in none of two cities": {`{"conditions":[{"field":"city","operator":"not_in","value":["İstanbul","Van"]}]}`, []int64{2}},
		"added to the cart":     {`{"conditions":[{"field":"cart_add","operator":"in_last_days","value":30}]}`, []int64{1}},
		"nothing in the cart":   {`{"conditions":[{"field":"cart_add","operator":"not_in_last_days","value":30}]}`, []int64{2, 3, 4}},
		"bought":                {`{"conditions":[{"field":"purchase","operator":"in_last_days","value":30}]}`, []int64{2}},
		"bought nothing":        {`{"conditions":[{"field":"purchase","operator":"not_in_last_days","value":30}]}`, []int64{1, 3, 4}},
		"nobody": {`{"conditions":[
			{"field":"city","operator":"in","value":["Van"]},
			{"field":"purchase","operator":"in_last_days","value":365}]}`, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := audience(t, pool, tt.rule)
			if !slices.Equal(got, tt.want) {
				t.Errorf("users = %v, want %v", got, tt.want)
			}
		})
	}
}

// Users 2, 3 and 4 each fail exactly one condition, so dropping any condition
// changes the result.
func TestAudienceNeedsEveryCondition(t *testing.T) {
	pool := dbtest.New(t)
	_, err := pool.Exec(t.Context(), `
		insert into users values (1, '', 'İstanbul'), (2, '', 'Ankara'), (3, '', 'İstanbul'), (4, '', 'İstanbul');
		insert into contacts select id, 'email', id || '@example.com', true from users;
		insert into events (user_id, type, occurred_at)
			select id, 'cart_add', now() - interval '5 days' from users where id <> 3;
		insert into events (user_id, type, occurred_at) values (4, 'purchase', now() - interval '5 days');`)
	if err != nil {
		t.Fatalf("insert users: %v", err)
	}

	if got, want := audience(t, pool, exampleBrief), []int64{1}; !slices.Equal(got, want) {
		t.Errorf("users = %v, want %v", got, want)
	}
}

func TestCount(t *testing.T) {
	const inVan = `{"conditions":[{"field":"city","operator":"in","value":["Van"]}]}`

	tests := map[string]struct {
		contacts string // Users 1 and 2 are in Van, 3 is in Ankara.
		want     Counts
	}{
		"channels are counted separately": {`(1, 'sms', '+905000000001', true), (2, 'sms', '+905000000002', true),
			(1, 'email', '1@example.com', true), (2, 'email', '2@example.com', false)`, Counts{SMS: 2, Email: 1}},
		"a shared address counts once":   {`(1, 'sms', '+905000000001', true), (2, 'sms', '+905000000001', true)`, Counts{SMS: 1}},
		"one refusal blocks the address": {`(1, 'sms', '+905000000001', true), (2, 'sms', '+905000000001', false)`, Counts{}},
		"a refusal outside the audience blocks it too": {
			`(1, 'email', '1@example.com', true), (3, 'email', '1@example.com', false)`, Counts{}},
		"nobody has an address": {`(3, 'sms', '+905000000003', true)`, Counts{}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			pool := dbtest.New(t)
			_, err := pool.Exec(t.Context(), `insert into users values (1, '', 'Van'), (2, '', 'Van'), (3, '', 'Ankara');
				insert into contacts values `+tt.contacts)
			if err != nil {
				t.Fatalf("insert users: %v", err)
			}

			got, err := Count(t.Context(), pool, parse(t, inVan))
			if err != nil {
				t.Fatalf("Count: %v", err)
			}
			if got != tt.want {
				t.Errorf("counts = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// A rule built without Parse must not get past the validation either.
func TestCountRejectsInvalidRule(t *testing.T) {
	if counts, err := Count(t.Context(), dbtest.New(t), Rule{}); err == nil {
		t.Errorf("Count = %+v for an empty rule, want an error", counts)
	}
}

func TestSeedDataFitsTheRule(t *testing.T) {
	pool := dbtest.New(t)
	if _, err := seed.Load(t.Context(), pool, time.Now()); err != nil {
		t.Fatalf("load seed data: %v", err)
	}

	rows, err := pool.Query(t.Context(), "select distinct city from users")
	if err != nil {
		t.Fatalf("query cities: %v", err)
	}
	seeded, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("read cities: %v", err)
	}
	for _, city := range seeded {
		if !slices.Contains(Cities, city) {
			t.Errorf("the seed uses the city %q, which a rule cannot select", city)
		}
	}

	counts, err := Count(t.Context(), pool, parse(t, exampleBrief))
	if err != nil {
		t.Fatalf("Count: %v", err)
	}
	if counts.SMS < 100 || counts.Email < 100 {
		t.Errorf("the example brief reaches %+v, too few for a demo", counts)
	}
}

func parse(t *testing.T, input string) Rule {
	t.Helper()
	rule, err := Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return rule
}

// audience returns the ids of the users that the rule selects.
func audience(t *testing.T, pool *pgxpool.Pool, rule string) []int64 {
	t.Helper()
	query, parameters, err := audienceQuery(parse(t, rule))
	if err != nil {
		t.Fatalf("audienceQuery: %v", err)
	}
	rows, err := pool.Query(t.Context(), "select user_id from ("+query+") audience order by user_id", parameters...)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatalf("read users: %v", err)
	}
	return ids
}
