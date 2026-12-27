// Package segment holds the audience rule of a campaign. It validates the rule,
// translates it into a parameterized query and counts the addresses it reaches.
package segment

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
)

const (
	maxConditions = 10
	maxDays       = 365
)

// Rule selects users. All conditions must hold. The rule comes from an LLM, so
// nothing in it is trusted: use Parse to read one.
type Rule struct {
	// AllUsers selects everyone. It has to be requested explicitly, because a
	// rule that lost its conditions must not reach everyone.
	AllUsers   bool        `json:"all_users"`
	Conditions []Condition `json:"conditions"`
}

// Condition compares one field with a value. The operator decides the type of
// the value: a list of cities or a number of days.
type Condition struct {
	Field    string         `json:"field"`
	Operator string         `json:"operator"`
	Value    jsontext.Value `json:"value"`
}

// Parse reads a rule and rejects everything the backend does not know: other
// fields and operators, values out of range and an empty list of conditions.
// Version 2 of encoding/json also rejects a repeated key. Version 1 would keep
// only the last one, and a second "conditions" would silently widen the audience.
func Parse(data []byte) (Rule, error) {
	var rule Rule
	if err := json.Unmarshal(data, &rule, json.RejectUnknownMembers(true)); err != nil {
		return Rule{}, fmt.Errorf("read segment rule: %w", err)
	}
	if _, _, err := rule.where(); err != nil {
		return Rule{}, err
	}
	return rule, nil
}

// operators is the allowlist of what a condition can say. Each entry checks the
// value and returns it as the query parameter, together with the SQL that uses
// it. Validation and translation are one step, so they cannot disagree.
var operators = map[string]map[string]struct {
	parameter func(jsontext.Value) (any, error)
	sql       string // %d is the number of the parameter.
}{
	"city": {
		"in":     {cities, "u.city = any($%d)"},
		"not_in": {cities, "u.city <> all($%d)"},
	},
	"cart_add": {
		"in_last_days":     {days, "exists " + recentCartAdd},
		"not_in_last_days": {days, "not exists " + recentCartAdd},
	},
	"purchase": {
		"in_last_days":     {days, "exists " + recentPurchase},
		"not_in_last_days": {days, "not exists " + recentPurchase},
	},
}

const (
	recentCartAdd = `(select from events e where e.user_id = u.id
		and e.type = 'cart_add' and e.occurred_at > now() - make_interval(days => $%d))`
	recentPurchase = `(select from events e where e.user_id = u.id
		and e.type = 'purchase' and e.occurred_at > now() - make_interval(days => $%d))`
)

// where returns the SQL conditions on the users table, aliased as u, and their
// parameters. It fails if the rule is not valid.
func (r Rule) where() (conditions []string, parameters []any, err error) {
	switch {
	case r.AllUsers && len(r.Conditions) > 0:
		return nil, nil, errors.New("segment rule selects all users but also has conditions")
	case !r.AllUsers && len(r.Conditions) == 0:
		return nil, nil, errors.New("segment rule has no conditions")
	case len(r.Conditions) > maxConditions:
		return nil, nil, fmt.Errorf("segment rule has %d conditions, at most %d are allowed", len(r.Conditions), maxConditions)
	}

	for i, c := range r.Conditions {
		fieldOperators, known := operators[c.Field]
		if !known {
			return nil, nil, fmt.Errorf("condition %d: unknown field %q", i+1, c.Field)
		}
		operator, known := fieldOperators[c.Operator]
		if !known {
			return nil, nil, fmt.Errorf("condition %d: unknown operator %q for field %q", i+1, c.Operator, c.Field)
		}
		parameter, err := operator.parameter(c.Value)
		if err != nil {
			return nil, nil, fmt.Errorf("condition %d: field %q: %w", i+1, c.Field, err)
		}
		parameters = append(parameters, parameter)
		conditions = append(conditions, fmt.Sprintf(operator.sql, len(parameters)))
	}
	return conditions, parameters, nil
}

func days(value jsontext.Value) (any, error) {
	var n int
	if err := json.Unmarshal(value, &n); err != nil {
		return nil, errors.New("value must be a whole number of days")
	}
	if n < 1 || n > maxDays {
		return nil, fmt.Errorf("value must be between 1 and %d days, not %d", maxDays, n)
	}
	return n, nil
}

func cities(value jsontext.Value) (any, error) {
	var names []string
	if err := json.Unmarshal(value, &names); err != nil {
		return nil, errors.New("value must be a list of cities")
	}
	if len(names) == 0 {
		return nil, errors.New("the list of cities is empty")
	}
	for _, name := range names {
		if !slices.Contains(Cities, name) {
			return nil, fmt.Errorf("unknown city %q", name)
		}
	}
	return names, nil
}
