package submodule

import (
	"go.uber.org/fx"

	logging_instrumentation "github.com/greencoda/mcp-postgres/internal/instrumentation/logging"
	metrics_instrumentation "github.com/greencoda/mcp-postgres/internal/instrumentation/metrics"
)

var InstrumentationModule = fx.Module(
	"instrumentation",
	fx.Provide(
		logging_instrumentation.NewZeroLogger,
		metrics_instrumentation.NewMetrics,
	),
	fx.Supply(
		metrics_instrumentation.NewGinPrometheus(),
	),
)
