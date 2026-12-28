package segment

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smartcampaign/internal/contact"
)

// Counts is the number of addresses a campaign reaches on each channel. An
// address shared by several users counts once.
type Counts struct {
	SMS   int `json:"sms"`
	Email int `json:"email"`
}

// Only returns the counts with those of other channels set to zero.
func (c Counts) Only(channels []contact.Channel) Counts {
	if !slices.Contains(channels, contact.SMS) {
		c.SMS = 0
	}
	if !slices.Contains(channels, contact.Email) {
		c.Email = 0
	}
	return c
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

// Recipient is the user who stands for an address.
type Recipient struct {
	UserID    int64
	FirstName string
	Channel   contact.Channel
	Address   string
}

// Recipients returns one recipient for each address that the rule reaches on the
// given channels. If the rule selects several users with the same address, it is
// the one with the lowest id.
func Recipients(ctx context.Context, tx pgx.Tx, rule Rule, channels []contact.Channel) ([]Recipient, error) {
	audience, parameters, err := audienceQuery(rule)
	if err != nil {
		return nil, err
	}
	parameters = append(parameters, channels)

	rows, err := tx.Query(ctx, fmt.Sprintf(`
		select distinct on (channel, address) user_id, first_name, channel, address
		from (%s) audience
		where channel = any($%d)
		order by channel, address, user_id`, audience, len(parameters)), parameters...)
	if err != nil {
		return nil, fmt.Errorf("select recipients: %w", err)
	}
	recipients, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Recipient])
	if err != nil {
		return nil, fmt.Errorf("select recipients: %w", err)
	}
	return recipients, nil
}

// audienceQuery selects user_id, first_name, channel and address of everyone the rule
// reaches. Users who share an address each have a row. An address is left out if
// any user with it lacks consent, even one that the rule does not select.
func audienceQuery(rule Rule) (query string, parameters []any, err error) {
	conditions, parameters, err := rule.where()
	if err != nil {
		return "", nil, err
	}
	conditions = append(conditions, `not exists (select from contacts other
		where other.channel = c.channel and other.address = c.address and not other.consent)`)

	return `select u.id as user_id, u.first_name, c.channel, c.address
		from users u join contacts c on c.user_id = u.id
		where ` + strings.Join(conditions, "\n\t\tand "), parameters, nil
}
