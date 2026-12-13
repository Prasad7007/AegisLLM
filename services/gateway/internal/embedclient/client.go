package embedclient

import (
	"context"
	"fmt"
	"time"

	embedv1 "github.com/Prasad7007/aegisllm/proto/gen/go/embedv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

/*
Client wraps the gRPC connection to the Python embedding sidecar.
*/
type Client struct {
	conn   *grpc.ClientConn
	client embedv1.EmbedderServiceClient
}

/*
New dials the Python embedding sidecar over insecure gRPC and returns a Client.

Inputs:
  - addr: Target gRPC host:port address (e.g., localhost:50051).

Outputs:
  - *Client: Connected embedding gRPC client wrapper.
  - error: Non-nil if dialing the gRPC target fails.
*/
func New(addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial embedder at %s: %w", addr, err)
	}
	return &Client{
		conn:   conn,
		client: embedv1.NewEmbedderServiceClient(conn),
	}, nil
}

/*
Embed requests a 384-dimensional float32 embedding vector for the input text.

Inputs:
  - ctx: Context for cancellation and deadlines.
  - text: Normalized user prompt string.

Outputs:
  - []float32: 384-dimensional embedding vector.
  - error: Non-nil if the gRPC Embed RPC fails.
*/
func (c *Client) Embed(ctx context.Context, text string) ([]float32, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	resp, err := c.client.Embed(rpcCtx, &embedv1.EmbedRequest{Text: text})
	if err != nil {
		return nil, fmt.Errorf("embed rpc failed: %w", err)
	}
	return resp.GetVector(), nil
}

/*
Close closes the underlying gRPC client connection.

Inputs:
  - None (operates on receiver Client).

Outputs:
  - error: Non-nil if closing the connection fails.
*/
func (c *Client) Close() error {
	return c.conn.Close()
}
