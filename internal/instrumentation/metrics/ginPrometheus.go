package metrics

import (
	"github.com/gin-gonic/gin"

	ginprometheus "github.com/zsais/go-gin-prometheus"
)

// MetricsPath is the Actuator-style Prometheus scrape path.
const MetricsPath = "/actuator/prometheus"

const unmatchedRouteLabel = "unmatched"

// NewGinPrometheus returns HTTP request metrics that also serve the Prometheus endpoint at
// MetricsPath.
func NewGinPrometheus() *ginprometheus.Prometheus {
	ginPrometheus := ginprometheus.NewPrometheus("http")
	ginPrometheus.MetricsPath = MetricsPath

	// Label by route template, never by raw path: scanners probing random URLs would otherwise
	// create an unbounded number of series.
	ginPrometheus.ReqCntURLLabelMappingFn = func(c *gin.Context) string {
		if route := c.FullPath(); route != "" {
			return route
		}

		return unmatchedRouteLabel
	}

	return ginPrometheus
}
