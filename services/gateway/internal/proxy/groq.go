package proxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

/*
UpstreamClient forwards chat completion requests to an OpenAI-compatible LLM provider.
*/
type UpstreamClient struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

/*
NewUpstreamClient constructs an UpstreamClient for the target provider base URL and API key.

Inputs:
  - baseURL: Provider base URL (e.g., https://api.groq.com/openai/v1).
  - apiKey: Bearer API key for upstream authentication.

Outputs:
  - *UpstreamClient: Configured HTTP client wrapper.
*/
func NewUpstreamClient(baseURL, apiKey string) *UpstreamClient {
	return &UpstreamClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

/*
ForwardChatCompletion sends the raw JSON request body to /chat/completions and returns the HTTP response.

Inputs:
  - ctx: Context for cancellation and deadlines.
  - body: Raw JSON request payload matching the OpenAI chat completions schema.

Outputs:
  - *http.Response: Open HTTP response whose Body must be closed by the caller.
  - error: Non-nil if request construction or network transport fails.
*/
func (u *UpstreamClient) ForwardChatCompletion(ctx context.Context, body []byte) (*http.Response, error) {
	endpoint := u.baseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build upstream request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if u.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+u.apiKey)
	}

	resp, err := u.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request failed: %w", err)
	}
	return resp, nil
}

/*
ReadAllAndClose reads the full response body and closes the underlying stream.

Inputs:
  - resp: HTTP response returned by ForwardChatCompletion.

Outputs:
  - []byte: Full response body bytes.
  - error: Non-nil if reading fails.
*/
func ReadAllAndClose(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}
