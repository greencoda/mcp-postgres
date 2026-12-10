package logging

import (
	"github.com/rs/zerolog"
	"go.uber.org/fx/fxevent"

	logging_instrumentation "github.com/greencoda/pkg/instrumentation/logging"

	app_config "github.com/greencoda/mcp-postgres/internal/config/app"
)

// NewFXLogger returns a new fxevent.Logger for the FX lifecycle events
func NewFXLogger(
	appConfig *app_config.Config,
	logger zerolog.Logger,
) fxevent.Logger {
	return logging_instrumentation.NewFXLogger(
		logging_instrumentation.FXLoggerParams{
			ReleaseStage: appConfig.ReleaseStage,
			Logger:       logger,
		},
	)
}
