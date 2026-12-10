// Package clientContext carries the authenticated client identity through a request context, so
// tool handlers can tag metrics and logs with it.
package clientContext

import "context"

const unknownClient = "unknown"

type contextKey struct{}

// Client is an authenticated caller. Name labels metrics and logs (auth.clients key, "jwt" or
// "dynamic"); ID is the client_id / user identity behind it.
type Client struct {
	Name string
	ID   string
}

func NewContext(ctx context.Context, client Client) context.Context {
	return context.WithValue(ctx, contextKey{}, client)
}

// FromContext returns the client in ctx, or a client named "unknown" when there is none (for
// example in tests that call tools directly).
func FromContext(ctx context.Context) Client {
	if client, ok := ctx.Value(contextKey{}).(Client); ok {
		return client
	}

	return Client{Name: unknownClient}
}
