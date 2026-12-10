package submodule

import (
	"go.uber.org/fx"

	postgres_client "github.com/greencoda/mcp-postgres/internal/client/postgres"
)

var ClientModule = fx.Module(
	"client",
	fx.Provide(
		postgres_client.NewPool,
	),
)
