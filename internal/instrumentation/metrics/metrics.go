package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	app_config "github.com/greencoda/mcp-postgres/internal/config/app"
)

// Label values shared by callers.
const (
	ResultSuccess = "success"
	ResultFailure = "failure"
	StatusSuccess = "success"
	StatusError   = "error"
	UnknownClient = "unknown"
)

// Metrics holds the custom Prometheus series (e.g. mcp_auth_requests_total).
type Metrics struct {
	// AuthRequests counts authentication attempts by result and client.
	AuthRequests *prometheus.CounterVec
	// ToolDuration observes tool latency by tool, status and client.
	ToolDuration *prometheus.HistogramVec
	// QueryRows observes the number of rows returned by query_database per client.
	QueryRows *prometheus.HistogramVec
	// DescribeTableCalls counts describe_table calls by client and table.
	DescribeTableCalls *prometheus.CounterVec
	// ToolRejected counts requests rejected by validation, by client, tool and reason.
	ToolRejected *prometheus.CounterVec
}

func NewMetrics(appConfig *app_config.Config) *Metrics {
	return NewMetricsWithRegisterer(prometheus.DefaultRegisterer, appConfig.Name)
}

// NewMetricsWithRegisterer registers the metrics on registerer; tests pass their own registry to
// avoid duplicate-registration panics.
func NewMetricsWithRegisterer(registerer prometheus.Registerer, application string) *Metrics {
	factory := promauto.With(prometheus.WrapRegistererWith(prometheus.Labels{"application": application}, registerer))

	return &Metrics{
		AuthRequests: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "mcp_auth_requests_total",
			Help: "Authentication attempts on the MCP endpoint.",
		}, []string{"result", "client"}),
		ToolDuration: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "mcp_tool_duration_seconds",
			Help:    "MCP tool execution time.",
			Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120},
		}, []string{"tool", "status", "client"}),
		QueryRows: factory.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "mcp_query_rows",
			Help:    "Rows returned per query_database call.",
			Buckets: []float64{0, 1, 10, 50, 100, 250, 500, 1000, 5000},
		}, []string{"client"}),
		DescribeTableCalls: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "mcp_describe_table_calls_total",
			Help: "describe_table calls per client and table.",
		}, []string{"client", "table"}),
		ToolRejected: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "mcp_tool_rejected_total",
			Help: "Tool calls rejected by validation.",
		}, []string{"client", "tool", "reason"}),
	}
}
