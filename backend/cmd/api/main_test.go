package main

import (
	"testing"

	"smartcampaign/internal/llm"
)

func TestChooseModel(t *testing.T) {
	for _, noKey := range []string{"", " \n"} {
		if model, ok := chooseModel(noKey).(llm.Mock); !ok {
			t.Errorf("key %q: model = %T, want the mock LLM", noKey, model)
		}
	}
	if model, ok := chooseModel("key").(llm.Claude); !ok {
		t.Errorf("model = %T, want Claude", model)
	}
}
