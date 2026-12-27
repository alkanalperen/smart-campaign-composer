package segment

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Counts is the number of addresses a campaign reaches on each channel. An
// address shared by several users counts once.
type Counts struct {
	SMS   int `json:"sms"`
	Email int `json:"email"`
}

// Count returns how many addresses the rule reaches right now.
func Count(ctx context.Context, pool *pgxpool.Pool, rule Rule) (Counts, error) {
	audience, parameters, err := audienceQuery(rule)
	if err != nil {
		return Counts{}, err
	}

	var counts Counts
	err = pool.QueryRow(ctx, `
		select count(distinct address) filter (where channel = 'sms'),
		       count(distinct address) filter (where channel = 'email')
		from (`+audience+`) audience`, parameters...).Scan(&counts.SMS, &counts.Email)
	if err != nil {
		return Counts{}, fmt.Errorf("count audience: %w", err)
	}
	return counts, nil
}

// audienceQuery selects user_id, channel and address of everyone the rule
// reaches. Users who share an address each have a row. An address is left out if
// any user with it lacks consent, even one that the rule does not select.
func audienceQuery(rule Rule) (query string, parameters []any, err error) {
	conditions, parameters, err := rule.where()
	if err != nil {
		return "", nil, err
	}
	conditions = append(conditions, `not exists (select from contacts other
		where other.channel = c.channel and other.address = c.address and not other.consent)`)

	return `select u.id as user_id, c.channel, c.address
		from users u join contacts c on c.user_id = u.id
		where ` + strings.Join(conditions, "\n\t\tand "), parameters, nil
}
