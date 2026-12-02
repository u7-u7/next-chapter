package handler

import (
	"errors"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerPreferencesHandler struct {
	service interfaces.CareerPreferencesService
}

func NewCareerPreferencesHandler(s interfaces.CareerPreferencesService) *CareerPreferencesHandler {
	return &CareerPreferencesHandler{s}
}
func (h *CareerPreferencesHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Get(c.Request.Context())
	preferencesReply(c, v, e)
}
func (h *CareerPreferencesHandler) Put(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerPreferenceWrite
	raw, ok := structureDecode(c, &in, 16*1024)
	if !ok {
		return
	}
	keys := []string{"expected_revision", "preferred_chat_model_id", "allow_model_transmission", "allow_interview_memory", "daily_model_call_limit"}
	if !structureKeys(raw, keys...) {
		preferencesReply(c, nil, types.ErrCareerPreferencesInvalid)
		return
	}
	for _, key := range keys {
		if !structureRequired(raw, key) {
			preferencesReply(c, nil, types.ErrCareerPreferencesInvalid)
			return
		}
	}
	v, e := h.service.Put(c.Request.Context(), in)
	preferencesReply(c, v, e)
}
func preferencesReply(c *gin.Context, v any, e error) {
	if errors.Is(e, types.ErrCareerPreferencesInvalid) {
		e = &apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: 422, Message: "Invalid private preference settings"}
	}
	careerReply(c, 200, v, e)
}
