package handler

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerInterviewContextHistoryHandler struct {
	service interfaces.CareerInterviewContextHistoryService
}

func NewCareerInterviewContextHistoryHandler(s interfaces.CareerInterviewContextHistoryService) *CareerInterviewContextHistoryHandler {
	return &CareerInterviewContextHistoryHandler{s}
}
func (h *CareerInterviewContextHistoryHandler) List(c *gin.Context) {
	careerSourceHeaders(c)
	limit, offset, e := structurePage(c)
	if e != nil || !applicationQuery(c, "limit", "offset") || !careerReadBodyEmpty(c) || limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		interviewBad(c)
		return
	}
	rows, total, e := h.service.ListContextRuns(c.Request.Context(), c.Param("session_id"), limit, offset)
	if e != nil {
		interviewGenerationReply(c, 0, nil, e)
		return
	}
	if rows == nil {
		rows = []types.CareerInterviewRunHistoryItem{}
	}
	for _, v := range rows {
		if !((v.Kind == "run" && v.Run != nil && v.Tombstone == nil) || (v.Kind == "tombstone" && v.Run == nil && v.Tombstone != nil)) {
			careerError(c, types.ErrCareerConflict)
			return
		}
	}
	c.JSON(200, gin.H{"success": true, "data": gin.H{"items": rows, "total": total, "limit": limit, "offset": offset}})
}
