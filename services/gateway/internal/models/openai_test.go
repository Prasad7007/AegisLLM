package models

import "testing"

func TestEffectiveTemperature(t *testing.T) {
	reqDefault := ChatCompletionRequest{Model: "llama-3.1-8b-instant"}
	if got := reqDefault.EffectiveTemperature(); got != 1.0 {
		t.Fatalf("expected default temperature 1.0, got %v", got)
	}

	zero := 0.0
	reqZero := ChatCompletionRequest{Model: "llama-3.1-8b-instant", Temperature: &zero}
	if got := reqZero.EffectiveTemperature(); got != 0.0 {
		t.Fatalf("expected temperature 0.0, got %v", got)
	}
}

func TestNormalizedPrompt(t *testing.T) {
	req := ChatCompletionRequest{
		Model: "llama-3.1-8b-instant",
		Messages: []ChatMessage{
			{Role: "system", Content: "You are helpful."},
			{Role: "user", Content: "  What   is   Redis? \n\t "},
		},
	}
	if got := req.NormalizedPrompt(); got != "What is Redis?" {
		t.Fatalf("expected normalized prompt %q, got %q", "What is Redis?", got)
	}

	systemOnly := ChatCompletionRequest{
		Model: "llama-3.1-8b-instant",
		Messages: []ChatMessage{
			{Role: "system", Content: "You are helpful."},
		},
	}
	if got := systemOnly.NormalizedPrompt(); got != "" {
		t.Fatalf("expected empty prompt when no user message exists, got %q", got)
	}
}
