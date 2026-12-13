package models

import (
	"strings"
)

/*
ChatMessage represents a single message turn in an OpenAI-compatible chat request.
*/
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

/*
ChatCompletionRequest represents the OpenAI POST /v1/chat/completions payload.
*/
type ChatCompletionRequest struct {
	Model       string        `json:"model" binding:"required"`
	Messages    []ChatMessage `json:"messages" binding:"required,min=1"`
	Temperature *float64      `json:"temperature,omitempty"`
	Stream      bool          `json:"stream,omitempty"`
	MaxTokens   *int          `json:"max_tokens,omitempty"`
}

/*
EffectiveTemperature returns the configured temperature or the OpenAI default of 1.0.

Inputs:
  - None (operates on receiver ChatCompletionRequest).

Outputs:
  - float64: Effective temperature value.
*/
func (r ChatCompletionRequest) EffectiveTemperature() float64 {
	if r.Temperature == nil {
		return 1.0
	}
	return *r.Temperature
}

/*
NormalizedPrompt extracts and normalizes the latest user prompt for embedding.

Inputs:
  - None (operates on receiver ChatCompletionRequest).

Outputs:
  - string: Trimmed, whitespace-collapsed user prompt text, or empty string if no user turn exists.
*/
func (r ChatCompletionRequest) NormalizedPrompt() string {
	for i := len(r.Messages) - 1; i >= 0; i-- {
		if r.Messages[i].Role == "user" {
			return strings.Join(strings.Fields(strings.TrimSpace(r.Messages[i].Content)), " ")
		}
	}
	return ""
}
