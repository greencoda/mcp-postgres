package mcp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"go.uber.org/fx"

	server_config "github.com/greencoda/mcp-postgres/internal/config/server"
)

const (
	serverName        = "MCP"
	readHeaderTimeout = 10 * time.Second
)

type IServer interface {
	Start(context.Context) error
	Stop(context.Context) error
}

type Server struct {
	httpServer      *http.Server
	shutdownTimeout time.Duration

	logger zerolog.Logger
}

type ServerParams struct {
	fx.In

	Router       *gin.Engine
	ServerConfig *server_config.Config

	Logger zerolog.Logger
}

func NewServer(
	params ServerParams,
) IServer {
	return &Server{
		logger:          params.Logger,
		shutdownTimeout: params.ServerConfig.ShutdownTimeout,
		httpServer: &http.Server{
			Addr:              ":" + strconv.Itoa(params.ServerConfig.Port),
			Handler:           params.Router,
			ReadHeaderTimeout: readHeaderTimeout,
		},
	}
}

// Start binds the port synchronously, so a port conflict fails startup instead of a goroutine.
func (s *Server) Start(ctx context.Context) error {
	listener, err := net.Listen("tcp", s.httpServer.Addr)
	if err != nil {
		return err
	}

	s.logger.Info().Msgf("starting %s on %s", serverName, s.httpServer.Addr)

	go func() {
		if err := s.httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Fatal().Err(err).Msgf("%s server failed", serverName)
		}
	}()

	return nil
}

// Stop waits up to the configured shutdown timeout for in-flight requests (including running
// queries) to finish.
func (s *Server) Stop(ctx context.Context) error {
	s.logger.Info().Msgf("stopping %s", serverName)

	shutdownCtx, cancel := context.WithTimeout(ctx, s.shutdownTimeout)
	defer cancel()

	return s.httpServer.Shutdown(shutdownCtx)
}
