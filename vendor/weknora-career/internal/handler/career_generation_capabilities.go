package handler

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"net/http"
)

type CareerGenerationCapabilitiesService interface {
	Capabilities(context.Context, ...string) (*service.CareerGenerationCapabilities, error)
}
type CareerGenerationCapabilitiesHandler struct {
	service CareerGenerationCapabilitiesService
}

func NewCareerGenerationCapabilitiesHandler(s CareerGenerationCapabilitiesService) *CareerGenerationCapabilitiesHandler {
	return &CareerGenerationCapabilitiesHandler{service: s}
}
func (h *CareerGenerationCapabilitiesHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c, "operation") {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	op := c.Query("operation")
	_, present := c.Request.URL.Query()["operation"]
	if present && op != types.CareerGenerationRewrite {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	var result *service.CareerGenerationCapabilities
	var err error
	if present {
		result, err = h.service.Capabilities(c.Request.Context(), op)
	} else {
		result, err = h.service.Capabilities(c.Request.Context())
	}
	generationConsentReply(c, http.StatusOK, result, err)
}
