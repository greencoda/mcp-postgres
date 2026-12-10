// Package securityHeaders adds standard security response headers, which the
// OAuth login form in particular relies on (no framing, no caching of credentials pages).
package securityHeaders

import "github.com/gin-gonic/gin"

const hstsMaxAge = "max-age=31536000; includeSubDomains"

func Handler(ctx *gin.Context) {
	header := ctx.Writer.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Cache-Control", "no-cache, no-store, max-age=0, must-revalidate")
	header.Set("Pragma", "no-cache")
	header.Set("Expires", "0")

	if ctx.Request.TLS != nil || ctx.GetHeader("X-Forwarded-Proto") == "https" {
		header.Set("Strict-Transport-Security", hstsMaxAge)
	}

	ctx.Next()
}
