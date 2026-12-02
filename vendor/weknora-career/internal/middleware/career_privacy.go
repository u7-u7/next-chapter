package middleware

import "github.com/gin-gonic/gin"

// CareerPrivacy must be registered before Auth so private payloads and denied
// requests have the same cache boundary. It does not grant resource access.
func CareerPrivacy() gin.HandlerFunc {
	return func(c *gin.Context) {
		if isCareerRequest(c.Request.URL.Path) {
			c.Header("Cache-Control", "private, no-store")
			c.Header("Pragma", "no-cache")
			c.Header("X-Content-Type-Options", "nosniff")
			c.Writer.Header().Add("Vary", "Authorization, X-Tenant-ID")
		}
		c.Next()
	}
}
