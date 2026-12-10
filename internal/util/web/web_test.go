package web_test

import (
	"crypto/tls"
	"net/http/httptest"
	"testing"

	. "github.com/smartystreets/goconvey/convey"

	"github.com/greencoda/mcp-postgres/internal/util/web"
)

func Test_BaseURL(t *testing.T) {
	Convey("Given a direct request", t, func() {
		req := httptest.NewRequest("GET", "http://localhost:8080/x", nil)

		Convey("The host and non-default port are used", func() {
			So(web.BaseURL(req), ShouldEqual, "http://localhost:8080")
		})
	})

	Convey("Given a direct request on a default port", t, func() {
		req := httptest.NewRequest("GET", "http://example.com:80/x", nil)

		So(web.BaseURL(req), ShouldEqual, "http://example.com")
	})

	Convey("Given a TLS request", t, func() {
		req := httptest.NewRequest("GET", "https://example.com/x", nil)
		req.TLS = &tls.ConnectionState{}

		So(web.BaseURL(req), ShouldEqual, "https://example.com")
	})

	Convey("Given a request forwarded by an ingress on a private address", t, func() {
		req := httptest.NewRequest("GET", "http://10.0.0.5:8080/x", nil)
		req.RemoteAddr = "10.1.2.3:43210"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", "mcp.example.com")
		req.Header.Set("X-Forwarded-Port", "443")

		Convey("The forwarded scheme and host are used", func() {
			So(web.BaseURL(req), ShouldEqual, "https://mcp.example.com")
		})
	})

	Convey("Given forwarded headers from a public address", t, func() {
		req := httptest.NewRequest("GET", "http://localhost:8080/x", nil)
		req.RemoteAddr = "203.0.113.7:43210"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", "evil.example")

		Convey("They are ignored", func() {
			So(web.BaseURL(req), ShouldEqual, "http://localhost:8080")
		})
	})
}

func Test_SanitizeForLog(t *testing.T) {
	Convey("CR and LF are replaced", t, func() {
		So(web.SanitizeForLog("a\r\nb"), ShouldEqual, "a  b")
	})
}
