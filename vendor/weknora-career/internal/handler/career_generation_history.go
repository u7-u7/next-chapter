package handler

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"net/http"
)

type CareerGenerationHistoryHandler struct {
	service interfaces.CareerGenerationHistoryService
}

func NewCareerGenerationHistoryHandler(s interfaces.CareerGenerationHistoryService) *CareerGenerationHistoryHandler {
	return &CareerGenerationHistoryHandler{service: s}
}
func (h *CareerGenerationHistoryHandler) List(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, err := structurePage(c)
	if err != nil || !proposalReviewQuery(c, "limit", "offset", "operation") || limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	op := c.Query("operation")
	_, present := c.Request.URL.Query()["operation"]
	if present && op != types.CareerGenerationRewrite {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	var rows []*types.CareerGenerationRun
	var total int64
	if present {
		rows, total, err = h.service.List(c.Request.Context(), c.Param("composition_id"), limit, offset, op)
	} else {
		rows, total, err = h.service.List(c.Request.Context(), c.Param("composition_id"), limit, offset)
	}
	if err != nil {
		generationConsentReply(c, 0, nil, err)
		return
	}
	if rows == nil {
		rows = []*types.CareerGenerationRun{}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
