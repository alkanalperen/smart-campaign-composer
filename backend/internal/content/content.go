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

var lineBreaks = regexp.MustCompile(`\s*\n\s*`)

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
		SMS:          PlainText(c.SMS),
		EmailSubject: lineBreaks.ReplaceAllString(PlainText(c.EmailSubject), " "),
		EmailBody:    PlainText(c.EmailBody),
	}
}

// whitespace knows every kind of line break. The last character is a Braille cell
// without dots.
var whitespace = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\v", "\n", "\f", "\n",
	"\u0085", "\n", "\u2028", "\n", "\u2029", "\n", "\t", " ", "\u2800", " ")

// PlainText drops everything from a text that the marketer cannot see on the
// screen, and the spaces around it.
func PlainText(text string) string {
	previous := ' ' // The last character that stays.
	text = strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) || invisible(r) && !holdsEmoji(previous, r) {
			return -1
		}
		previous = r
		return r
	}, whitespace.Replace(text))
	return strings.TrimSpace(text)
}

// invisible reports whether a screen shows nothing for a character. Whole sentences
// can be written in such characters, and Claude can read them. Unicode calls them
// default ignorable, but Go only has the parts of that property.
func invisible(r rune) bool {
	return unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point) &&
		!unicode.Is(unicode.Prepended_Concatenation_Mark, r)
}

// holdsEmoji reports whether an invisible character can be a part of the emoji
// before it. A red heart is a black one with a style, and a family is several people
// with joiners in between. Some emoji start with a digit or a punctuation mark, but
// only one with a letter.
func holdsEmoji(previous, r rune) bool {
	const joiner, style = '\u200d', '\ufe0f'
	emoji := previous == 'ℹ' || unicode.In(previous, unicode.Symbol, unicode.Punct, unicode.Digit)
	return r == style && emoji || r == joiner && (emoji || previous == style)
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
