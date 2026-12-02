package middleware

import (
	"fmt"
	"runtime/debug"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

// Recovery is a middleware that recovers from panics
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				// Get request ID from context
				ctx := c.Request.Context()
				requestID, _ := c.Get("RequestID")
				// Parser/DB panics can embed document content. Keep a traceback
				// for diagnosis but never echo or log that value on private routes.
				if isCareerRequest(c.Request.URL.Path) {
					err = "Career request failed unexpectedly"
				}

				// Print stacktrace
				stacktrace := debug.Stack()
				// Log error with structured logger
				logger.ErrorWithFields(ctx, fmt.Errorf("panic: %v", err), logrus.Fields{
					"request_id": requestID,
					"stacktrace": string(stacktrace),
				})
				if isCareerRequest(c.Request.URL.Path) {
					c.AbortWithStatusJSON(500, gin.H{"success": false, "error": gin.H{
						"code": apperrors.ErrInternalServer, "message": "Career request failed unexpectedly",
					}})
					return
				}

				// 返回500错误
				c.AbortWithStatusJSON(500, gin.H{
					"error":   "Internal Server Error",
					"message": fmt.Sprintf("%v", err),
				})
			}
		}()

		c.Next()
	}
}
