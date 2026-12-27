package segment

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestParseAcceptsAndKeepsRule(t *testing.T) {
	tests := map[string]string{
		"example brief": `{"all_users":false,"conditions":[` +
			`{"field":"city","operator":"in","value":["İstanbul"]},` +
			`{"field":"cart_add","operator":"in_last_days","value":30},` +
			`{"field":"purchase","operator":"not_in_last_days","value":30}]}`,
		"all users":       `{"all_users":true,"conditions":[]}`,
		"shortest period": `{"all_users":false,"conditions":[{"field":"purchase","operator":"in_last_days","value":1}]}`,
		"longest period":  `{"all_users":false,"conditions":[{"field":"cart_add","operator":"not_in_last_days","value":365}]}`,
		"excluded cities": `{"all_users":false,"conditions":[{"field":"city","operator":"not_in","value":["Iğdır","Hakkâri"]}]}`,
		"most conditions": repeatCondition(maxConditions),
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			rule, err := Parse([]byte(input))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			got, err := json.Marshal(rule)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(got) != input {
				t.Errorf("rule = %s, want %s", got, input)
			}
		})
	}
}

func TestParseRejects(t *testing.T) {
	condition := func(field, operator, value string) string {
		return `{"conditions":[{"field":"` + field + `","operator":"` + operator + `","value":` + value + `}]}`
	}
	tests := map[string]struct{ input, wantError string }{
		"not JSON":                      {`select * from users`, "read segment rule"},
		"empty input":                   {``, "read segment rule"},
		"null":                          {`null`, "no conditions"},
		"second rule after the first":   {`{"all_users":true} {"all_users":true}`, "read segment rule"},
		"no conditions":                 {`{"conditions":[]}`, "no conditions"},
		"no conditions key":             {`{}`, "no conditions"},
		"all users and a condition":     {`{"all_users":true,"conditions":[{"field":"city","operator":"in","value":["Van"]}]}`, "also has conditions"},
		"too many conditions":           {repeatCondition(maxConditions + 1), "at most 10"},
		"conditions given twice":        {`{"conditions":[{"field":"city","operator":"in","value":["Van"]}],"conditions":[{"field":"cart_add","operator":"in_last_days","value":30}]}`, `duplicate object member name "conditions"`},
		"key in another case":           {`{"all_users":true,"Conditions":[]}`, `unknown object member name "Conditions"`},
		"unknown key in the rule":       {`{"all_users":true,"sql":"true"}`, `unknown object member name "sql"`},
		"unknown key in a condition":    {`{"conditions":[{"field":"city","operator":"in","value":["Van"],"or":[]}]}`, `unknown object member name "or"`},
		"unknown field":                 {condition("vip", "in", `["Van"]`), `unknown field "vip"`},
		"consent as a field":            {condition("consent", "in", `[false]`), `unknown field "consent"`},
		"SQL as a field":                {condition("u.city = u.city or u.city", "in", `["Van"]`), "unknown field"},
		"unknown operator":              {condition("city", "or", `["Van"]`), `unknown operator "or"`},
		"operator of another field":     {condition("city", "in_last_days", `30`), `unknown operator "in_last_days"`},
		"zero days":                     {condition("purchase", "in_last_days", `0`), "between 1 and 365"},
		"negative days":                 {condition("purchase", "in_last_days", `-30`), "between 1 and 365"},
		"too many days":                 {condition("purchase", "in_last_days", `366`), "between 1 and 365"},
		"fraction of a day":             {condition("purchase", "in_last_days", `1.5`), "whole number"},
		"days as text":                  {condition("purchase", "in_last_days", `"30"`), "whole number"},
		"null days":                     {condition("purchase", "in_last_days", `null`), "between 1 and 365"},
		"missing value":                 {`{"conditions":[{"field":"purchase","operator":"in_last_days"}]}`, "whole number"},
		"no cities":                     {condition("city", "in", `[]`), "empty"},
		"null cities":                   {condition("city", "in", `null`), "empty"},
		"city that is not a list":       {condition("city", "in", `"Van"`), "list of cities"},
		"unknown city":                  {condition("city", "in", `["Van","Berlin"]`), `unknown city "Berlin"`},
		"city in another spelling":      {condition("city", "in", `["Istanbul"]`), `unknown city "Istanbul"`},
		"SQL as a city":                 {condition("city", "in", `["Van'); drop table users; --"]`), "unknown city"},
		"second condition is not valid": {`{"conditions":[{"field":"city","operator":"in","value":["Van"]},{"field":"age","operator":"in","value":1}]}`, "condition 2"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rule, err := Parse([]byte(tt.input))
			if err == nil {
				t.Fatalf("Parse accepted the rule: %+v", rule)
			}
			if !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantError)
			}
		})
	}
}

func repeatCondition(n int) string {
	conditions := strings.Repeat(`{"field":"city","operator":"in","value":["Van"]},`, n)
	return `{"all_users":false,"conditions":[` + strings.TrimSuffix(conditions, ",") + `]}`
}
