// Package health serves the liveness, readiness and status endpoints.
package health

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/fx"

	app_config "github.com/greencoda/mcp-postgres/internal/config/app"
	mcp_config "github.com/greencoda/mcp-postgres/internal/config/mcp"
	database_service "github.com/greencoda/mcp-postgres/internal/service/database"
)

const (
	statusUp        = "UP"
	statusDown      = "DOWN"
	databasePingTTL = 2 * time.Second
)

type Controller struct {
	databaseService database_service.IService
	serviceName     string
	version         string
}

type ControllerParams struct {
	fx.In

	AppConfig       *app_config.Config
	MCPConfig       *mcp_config.Config
	DatabaseService database_service.IService
}

func NewController(params ControllerParams) *Controller {
	return &Controller{
		databaseService: params.DatabaseService,
		serviceName:     params.AppConfig.Name,
		version:         params.MCPConfig.ServerVersion,
	}
}

// Health answers GET /health, required by the MCP Guidelines §7.1 so the MCP gateway and
// smoke-test framework can confirm the server is running.
func (c *Controller) Health(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"version": c.version,
		"service": c.serviceName,
	})
}

// Liveness and Readiness use the Actuator-style probe paths. Neither checks the database: a database outage must not restart pods or take
// every replica out of the load balancer at once.
func (c *Controller) Liveness(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, gin.H{"status": statusUp})
}

func (c *Controller) Readiness(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, gin.H{"status": statusUp})
}

// Status answers GET /actuator/health with the overall state, including database connectivity.
func (c *Controller) Status(ctx *gin.Context) {
	pingCtx, cancel := context.WithTimeout(ctx.Request.Context(), databasePingTTL)
	defer cancel()

	if err := c.databaseService.Ping(pingCtx); err != nil {
		ctx.JSON(http.StatusServiceUnavailable, gin.H{"status": statusDown})

		return
	}

	ctx.JSON(http.StatusOK, gin.H{"status": statusUp})
}
