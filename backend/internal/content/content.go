// Package content holds the texts of a campaign. It checks them and fills in the
// first name.
package content

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"smartcampaign/internal/contact"
)

const (
	firstNameVariable = "{{first_name}}"

	// fallbackName replaces the variable for users whose first name is unknown.
	fallbackName = "Değerli müşterimiz"

	maxSMS          = 160
	maxEmailSubject = 80
	maxEmailBody    = 5000
)

// Content is the text of a campaign, before or after the variables are filled
// in. All of it is plain text. The fields of a channel that is not used are
// empty.
type Content struct {
	SMS          string `json:"sms"`
	EmailSubject string `json:"email_subject"`
	EmailBody    string `json:"email_body"`
}

// Problem is a reason why a text cannot be sent.
type Problem struct {
	Field string `json:"field"` // The JSON name of the field in Content.
	Code  Code   `json:"code"`
}

// Code says what is wrong with a text.
type Code string

const (
	Empty   Code = "empty"
	TooLong Code = "too_long"
	// UnknownVariable means that a curly brace is left after {{first_name}} is
	// filled in: another variable, or a misspelled one.
	UnknownVariable Code = "unknown_variable"
)

// Lengths is the number of characters in each text once the longest name is
// filled in.
type Lengths struct {
	SMS          int `json:"sms"`
	EmailSubject int `json:"email_subject"`
	EmailBody    int `json:"email_body"`
}

var lineBreaks = regexp.MustCompile(`\s*[\r\n]+\s*`)

// Clean drops the texts of unused channels and characters that do not belong
// into plain text. The subject becomes a single line, because a line break would
// end the header it is sent in.
func (c Content) Clean(channels []contact.Channel) Content {
	if !slices.Contains(channels, contact.SMS) {
		c.SMS = ""
	}
	if !slices.Contains(channels, contact.Email) {
		c.EmailSubject, c.EmailBody = "", ""
	}
	return Content{
		SMS:          plainText(c.SMS),
		EmailSubject: plainText(lineBreaks.ReplaceAllString(c.EmailSubject, " ")),
		EmailBody:    plainText(c.EmailBody),
	}
}

var whitespace = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", " ")

func plainText(text string) string {
	text = whitespace.Replace(text)
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, text)
	return strings.TrimSpace(text)
}

// Personalize fills in the first name of a user. An empty name gets a general
// form of address.
func (c Content) Personalize(firstName string) Content {
	if firstName == "" {
		firstName = fallbackName
	}
	replace := func(text string) string { return strings.ReplaceAll(text, firstNameVariable, firstName) }
	return Content{replace(c.SMS), replace(c.EmailSubject), replace(c.EmailBody)}
}

// Check looks for problems in the texts of the given channels. The limits apply
// to the text that is sent, so the variable counts as longestName characters, the
// length of the longest first name among the users.
func (c Content) Check(channels []contact.Channel, longestName int) ([]Problem, Lengths) {
	name := max(longestName, utf8.RuneCountInString(fallbackName))
	longest := c.Personalize(strings.Repeat("x", name))
	lengths := Lengths{
		SMS:          utf8.RuneCountInString(longest.SMS),
		EmailSubject: utf8.RuneCountInString(longest.EmailSubject),
		EmailBody:    utf8.RuneCountInString(longest.EmailBody),
	}

	problems := []Problem{}
	check := func(field, text string, length, limit int) {
		if strings.TrimSpace(text) == "" {
			problems = append(problems, Problem{field, Empty})
		}
		if length > limit {
			problems = append(problems, Problem{field, TooLong})
		}
		if strings.ContainsAny(text, "{}") {
			problems = append(problems, Problem{field, UnknownVariable})
		}
	}
	if slices.Contains(channels, contact.SMS) {
		check("sms", longest.SMS, lengths.SMS, maxSMS)
	}
	if slices.Contains(channels, contact.Email) {
		check("email_subject", longest.EmailSubject, lengths.EmailSubject, maxEmailSubject)
		check("email_body", longest.EmailBody, lengths.EmailBody, maxEmailBody)
	}
	return problems, lengths
}
