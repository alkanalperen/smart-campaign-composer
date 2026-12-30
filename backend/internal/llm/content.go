package llm

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"smartcampaign/internal/contact"
	"smartcampaign/internal/content"
)

// contentAttempts is how often the model may write the texts: once, and once more
// after it was told what is wrong.
const contentAttempts = 2

// ContentRequest asks a model for the texts of a campaign.
type ContentRequest struct {
	Brief    string
	Channels []contact.Channel
	// Rejected is nil on the first attempt.
	Rejected *RejectedContent
}

// RejectedContent is the previous answer and why it was not accepted.
type RejectedContent struct {
	Answer string `json:"answer"`
	Reason string `json:"reason"`
}

// WriteContent asks the model for the texts of a campaign. While the model is
// writing, show gets everything written so far. If the answer has problems, the
// model gets a second chance. Problems that remain are left to the caller: the
// marketer can fix them. An answer that cannot be read at all is an error.
func WriteContent(
	ctx context.Context, model Model, brief string, channels []contact.Channel,
	check func(content.Content) []content.Problem, show func(content.Content),
) (content.Content, error) {
	request := ContentRequest{Brief: brief, Channels: channels}
	for attempt := 1; ; attempt++ {
		began := time.Now()
		answer, err := streamContent(ctx, model, request, show)
		if err != nil {
			measure(writeContentCall, began, false, err)
			return content.Content{}, fmt.Errorf("ask the model to write the content: %w", err)
		}

		var written content.Content
		err = json.Unmarshal([]byte(answer), &written, json.RejectUnknownMembers(true))
		var problems []content.Problem
		if err == nil {
			problems = check(written)
		}
		measure(writeContentCall, began, err == nil && len(problems) == 0, err)
		if err == nil && (len(problems) == 0 || attempt == contentAttempts) {
			return written, nil
		}
		if attempt == contentAttempts {
			return content.Content{}, fmt.Errorf("read the content from the model: %w", err)
		}
		request.Rejected = &RejectedContent{Answer: answer, Reason: reason(err, problems)}
	}
}

func reason(err error, problems []content.Problem) string {
	if err != nil {
		return "invalid JSON: " + err.Error()
	}
	reasons := make([]string, len(problems))
	for i, problem := range problems {
		reasons[i] = problem.Field + ": " + string(problem.Code)
	}
	return strings.Join(reasons, ", ")
}

func streamContent(ctx context.Context, model Model, request ContentRequest, show func(content.Content)) (string, error) {
	var answer strings.Builder
	var shown content.Content
	for piece, err := range model.WriteContent(ctx, request) {
		if err != nil {
			return "", err
		}
		answer.WriteString(piece)
		if soFar, ok := readUnfinished(answer.String()); ok && soFar != shown {
			show(soFar)
			shown = soFar
		}
	}
	return answer.String(), nil
}

// readUnfinished reads JSON that breaks off inside a text, by closing the text
// and the object. It fails wherever else the JSON breaks off, such as inside an
// escape sequence; the next piece then helps.
func readUnfinished(answer string) (soFar content.Content, ok bool) {
	err := json.Unmarshal([]byte(answer+`"}`), &soFar)
	return soFar, err == nil
}
