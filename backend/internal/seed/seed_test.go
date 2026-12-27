package seed

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/db/dbtest"
)

// The expected results of the eval belong to exactly this data. If the change is
// intended, update the checksum and check those results again.
func TestGenerateNeverChanges(t *testing.T) {
	const want = "bb5939f0d2939b0cb30adaa37adb92ca5ca3cb93df6c14ea15dce8d450334ff5"

	if got := fmt.Sprintf("%x", sha256.Sum256(fmt.Append(nil, generate()))); got != want {
		t.Errorf("checksum of the seed data = %s, want %s", got, want)
	}
}

func TestLoad(t *testing.T) {
	pool := dbtest.New(t)
	load(t, pool, true)

	if got := count(t, pool, "select count(*) from users"); got != userCount {
		t.Errorf("users = %d, want %d", got, userCount)
	}

	// Besides the hand-written cases, the random users must also vary.
	atLeastOne := map[string]string{
		"phone shared, email not": `select count(*) from contacts a join contacts b on a.address = b.address and a.user_id < b.user_id
			where a.channel = 'sms' and not exists (select from contacts c join contacts d on c.address = d.address
				where c.user_id = a.user_id and d.user_id = b.user_id and c.channel = 'email')`,
		"email shared, phone not": `select count(*) from contacts a join contacts b on a.address = b.address and a.user_id < b.user_id
			where a.channel = 'email' and not exists (select from contacts c join contacts d on c.address = d.address
				where c.user_id = a.user_id and d.user_id = b.user_id and c.channel = 'sms')`,
		"consent to sms only": `select count(*) from contacts a join contacts b using (user_id)
			where a.channel = 'sms' and a.consent and b.channel = 'email' and not b.consent`,
		"consent to email only": `select count(*) from contacts a join contacts b using (user_id)
			where a.channel = 'email' and a.consent and b.channel = 'sms' and not b.consent`,
		"no events":     `select count(*) from users where id > 8 and not exists (select from events where user_id = users.id)`,
		"no first name": `select count(*) from users where id > 8 and first_name = ''`,
	}
	for name, query := range atLeastOne {
		if count(t, pool, query) == 0 {
			t.Errorf("no users with: %s", name)
		}
	}
	if got := count(t, pool, "select count(*) from events where occurred_at > now()"); got != 0 {
		t.Errorf("%d events are in the future", got)
	}
}

// The query is the example brief under decisions 3 and 11. The addresses it
// returns for the hand-written cases are the ones that may get a message.
func TestCasesOfExampleBrief(t *testing.T) {
	const query = `
		select distinct c.address
		from users u join contacts c on c.user_id = u.id
		where u.id <= 8
		  and u.city = 'İstanbul'
		  and exists (select from events e where e.user_id = u.id
		              and e.type = 'cart_add' and e.occurred_at > now() - interval '30 days')
		  and not exists (select from events e where e.user_id = u.id
		                  and e.type = 'purchase' and e.occurred_at > now() - interval '30 days')
		  and not exists (select from contacts other where other.channel = c.channel
		                  and other.address = c.address and not other.consent)
		order by c.address`

	pool := dbtest.New(t)
	load(t, pool, true)

	rows, err := pool.Query(t.Context(), query)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("read addresses: %v", err)
	}
	slices.Sort(got)
	want := []string{"+905000000001", "+905000000008", "user1@example.com", "user8@example.com"}
	if !slices.Equal(got, want) {
		t.Errorf("addresses = %v, want %v", got, want)
	}
}

func TestLoadTwiceKeepsChangedConsent(t *testing.T) {
	pool := dbtest.New(t)
	load(t, pool, true)
	events := count(t, pool, "select count(*) from events")
	if _, err := pool.Exec(t.Context(), "update contacts set consent = false where user_id = 1"); err != nil {
		t.Fatalf("withdraw consent: %v", err)
	}

	load(t, pool, false)

	if got := count(t, pool, "select count(*) from users"); got != userCount {
		t.Errorf("users = %d after the second Load, want %d", got, userCount)
	}
	if got := count(t, pool, "select count(*) from events"); got != events {
		t.Errorf("events = %d after the second Load, want %d", got, events)
	}
	if got := count(t, pool, "select count(*) from contacts where user_id = 1 and consent"); got != 0 {
		t.Error("the second Load restored a withdrawn consent")
	}
}

// Half a seed would pass for a complete one on the next start.
func TestLoadWritesAllOrNothing(t *testing.T) {
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), "drop table events"); err != nil {
		t.Fatalf("drop events: %v", err)
	}

	if _, err := Load(t.Context(), pool, time.Now()); err == nil {
		t.Fatal("Load succeeded without the events table")
	}
	if got := count(t, pool, "select count(*) from users"); got != 0 {
		t.Errorf("users = %d after a failed Load, want 0", got)
	}
}

func load(t *testing.T, pool *pgxpool.Pool, wantLoaded bool) {
	t.Helper()
	loaded, err := Load(t.Context(), pool, time.Now())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded != wantLoaded {
		t.Fatalf("Load reported loaded = %t, want %t", loaded, wantLoaded)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, query string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}
