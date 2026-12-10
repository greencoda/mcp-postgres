package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	. "github.com/smartystreets/goconvey/convey"

	mcp_config "github.com/greencoda/mcp-postgres/internal/config/mcp"
	"github.com/greencoda/mcp-postgres/internal/mcp"
	toolRepository_mcp "github.com/greencoda/mcp-postgres/internal/mcp/tool"
	database_service "github.com/greencoda/mcp-postgres/internal/service/database"
	"github.com/greencoda/mcp-postgres/internal/testutil"
)

type fakeDatabase struct{}

func (fakeDatabase) Guidelines() string { return "guidelines" }

func (fakeDatabase) ListTables(context.Context) ([]database_service.TableInfo, error) {
	return []database_service.TableInfo{{TableName: "users", TableType: "BASE TABLE"}}, nil
}

func (fakeDatabase) DescribeTable(context.Context, string) (*database_service.TableDescription, error) {
	return nil, errors.New("database connection failed: boom")
}

func (fakeDatabase) Query(_ context.Context, sql string) (*database_service.QueryResult, error) {
	if !strings.HasPrefix(sql, "SELECT") {
		return nil, database_service.NewValidationError("Only SELECT queries are permitted. Got: " + sql)
	}

	return &database_service.QueryResult{Rows: []database_service.Row{}, RowCount: 0}, nil
}

func (fakeDatabase) FirstAccessibleTable(context.Context) (string, bool) { return "users", true }
func (fakeDatabase) Ping(context.Context) error                          { return nil }

func newServer() *httptest.Server {
	cfg := &mcp_config.Config{ServerName: "mcp-postgres", ServerVersion: "1.0.0", Stateless: true}

	repository := toolRepository_mcp.NewRepository(toolRepository_mcp.RepositoryParams{
		DatabaseService: fakeDatabase{},
		Metrics:         testutil.NewMetrics(),
		Logger:          zerolog.Nop(),
	})
	server := mcp.NewServer(mcp.ServerParams{MCPConfig: cfg, MCPToolRepository: repository})

	return httptest.NewServer(mcp.NewTransport(mcp.TransportParams{MCPConfig: cfg, MCPServer: server}))
}

type rpcResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func post(url, body string) (*http.Response, rpcResponse) {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	So(err, ShouldBeNil)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2025-11-25")

	resp, err := http.DefaultClient.Do(req)
	So(err, ShouldBeNil)
	defer resp.Body.Close()

	var decoded rpcResponse
	if resp.StatusCode == http.StatusOK {
		So(resp.Header.Get("Content-Type"), ShouldStartWith, "application/json")
		So(json.NewDecoder(resp.Body).Decode(&decoded), ShouldBeNil)
	}

	return resp, decoded
}

func callTool(url, name, args string) map[string]any {
	_, response := post(url, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`)
	So(response.Error, ShouldBeNil)

	var result map[string]any
	So(json.Unmarshal(response.Result, &result), ShouldBeNil)

	return result
}

func errorEnvelope(result map[string]any) map[string]any {
	So(result["isError"], ShouldBeTrue)

	text := result["content"].([]any)[0].(map[string]any)["text"].(string)

	var envelope map[string]map[string]any
	So(json.Unmarshal([]byte(text), &envelope), ShouldBeNil)

	return envelope["error"]
}

func Test_Transport(t *testing.T) {
	Convey("Given the stateless MCP endpoint", t, func() {
		server := newServer()
		defer server.Close()

		Convey("initialize negotiates the protocol without issuing a session", func() {
			resp, response := post(server.URL, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
			So(resp.StatusCode, ShouldEqual, http.StatusOK)
			So(resp.Header.Get("Mcp-Session-Id"), ShouldBeEmpty)

			var result map[string]any
			So(json.Unmarshal(response.Result, &result), ShouldBeNil)
			So(result["protocolVersion"], ShouldEqual, "2025-11-25")
			So(result["serverInfo"].(map[string]any)["name"], ShouldEqual, "mcp-postgres")
		})

		Convey("tools/list exposes the four read-only tools", func() {
			_, response := post(server.URL, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
			So(response.Error, ShouldBeNil)

			var result struct {
				Tools []struct {
					Name        string         `json:"name"`
					Annotations map[string]any `json:"annotations"`
				} `json:"tools"`
			}
			So(json.Unmarshal(response.Result, &result), ShouldBeNil)

			names := make([]string, 0, len(result.Tools))
			for _, tool := range result.Tools {
				names = append(names, tool.Name)
				So(tool.Annotations["readOnlyHint"], ShouldBeTrue)
				So(tool.Annotations["destructiveHint"], ShouldBeFalse)
			}
			So(names, ShouldContain, "query_guidelines")
			So(names, ShouldContain, "list_tables")
			So(names, ShouldContain, "describe_table")
			So(names, ShouldContain, "query_database")
		})

		Convey("a successful call returns structured content", func() {
			result := callTool(server.URL, "list_tables", `{}`)
			So(result["isError"], ShouldBeNil)
			So(result["structuredContent"], ShouldNotBeNil)
		})

		Convey("a rejected statement returns the VALIDATION_ERROR envelope", func() {
			detail := errorEnvelope(callTool(server.URL, "query_database", `{"sql":"DELETE FROM users"}`))
			So(detail["code"], ShouldEqual, "VALIDATION_ERROR")
			So(detail["message"], ShouldStartWith, "Only SELECT queries are permitted")
		})

		Convey("an internal failure returns the INTERNAL_ERROR envelope", func() {
			detail := errorEnvelope(callTool(server.URL, "describe_table", `{"tableName":"users"}`))
			So(detail["code"], ShouldEqual, "INTERNAL_ERROR")
		})
	})
}
