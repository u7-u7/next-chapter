package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerDocumentHandler struct {
	service interfaces.CareerDocumentService
}

func NewCareerDocumentHandler(service interfaces.CareerDocumentService) *CareerDocumentHandler {
	return &CareerDocumentHandler{service: service}
}
func careerSourceHeaders(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	c.Header("Pragma", "no-cache")
	c.Writer.Header().Add("Vary", "Authorization, X-Tenant-ID")
	c.Header("X-Content-Type-Options", "nosniff")
}
func careerRouteKind(c *gin.Context) string {
	if strings.Contains(c.FullPath(), "/resumes") {
		return types.CareerResume
	}
	return types.CareerJob
}
func (h *CareerDocumentHandler) List(c *gin.Context) {
	careerSourceHeaders(c)
	limit, err := careerIntegerQuery(c, "limit", 50)
	if err != nil {
		careerError(c, err)
		return
	}
	offset, err := careerIntegerQuery(c, "offset", 0)
	if err != nil {
		careerError(c, err)
		return
	}
	rows, total, err := h.service.List(c.Request.Context(), careerRouteKind(c), int(limit), int(offset))
	if err != nil {
		careerError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerDocumentHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	value, err := h.service.Get(c.Request.Context(), careerRouteKind(c), c.Param("id"))
	careerReply(c, http.StatusOK, value, err)
}
func (h *CareerDocumentHandler) Delete(c *gin.Context) {
	careerSourceHeaders(c)
	revision, err := careerIntegerQuery(c, "expected_revision", 0)
	if err == nil {
		err = h.service.Delete(c.Request.Context(), careerRouteKind(c), c.Param("id"), revision)
	}
	if err != nil {
		careerError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
func (h *CareerDocumentHandler) WriteJob(c *gin.Context) {
	careerSourceHeaders(c)
	var input types.CareerJobWrite
	if !careerSourceJSON(c, &input) {
		return
	}
	value, err := h.service.WriteJob(c.Request.Context(), c.Param("id"), input)
	status := http.StatusCreated
	if c.Param("id") != "" || (value != nil && value.Replayed) {
		status = http.StatusOK
	}
	careerReply(c, status, value, err)
}
func (h *CareerDocumentHandler) UploadResume(c *gin.Context) {
	h.uploadFile(c, types.CareerResume)
}
func (h *CareerDocumentHandler) UploadJobFile(c *gin.Context) { h.uploadFile(c, types.CareerJob) }
func (h *CareerDocumentHandler) uploadFile(c *gin.Context, kind string) {
	careerSourceHeaders(c)
	if kind == types.CareerJob && !applicationQuery(c) {
		careerError(c, apperrors.NewValidationError("Unexpected upload query"))
		return
	}
	// Scope is checked before consuming a large multipart body as well as by service/repository.
	if _, err := types.CareerScopeFromContext(c.Request.Context()); err != nil {
		careerError(c, err)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 11*1024*1024)
	reader, err := c.Request.MultipartReader()
	if err != nil {
		careerError(c, apperrors.NewValidationError("Expected multipart upload"))
		return
	}
	input := types.CareerJobFileUpload{}
	seen := map[string]bool{}
	for {
		part, e := reader.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			careerError(c, apperrors.NewValidationError("Invalid or oversized multipart upload"))
			return
		}
		// Do not use Part.FileName(): it applies filepath.Base and would hide traversal input.
		disposition, params, e := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if e != nil || disposition != "form-data" {
			_ = part.Close()
			careerError(c, apperrors.NewValidationError("Invalid multipart field"))
			return
		}
		name := params["name"]
		if seen[name] || (name != "file" && name != "title" && name != "idempotency_key" && name != "expected_revision" && !(kind == types.CareerJob && (name == "company" || name == "location"))) {
			_ = part.Close()
			careerError(c, apperrors.NewValidationError("Unknown or duplicate upload field"))
			return
		}
		seen[name] = true
		_, hasFileName := params["filename"]
		if (name == "file") != hasFileName {
			_ = part.Close()
			careerError(c, apperrors.NewValidationError("Invalid upload field type"))
			return
		}
		max := int64(1024)
		if name == "file" {
			max = types.CareerMaxSourceBytes
		}
		data, e := io.ReadAll(io.LimitReader(part, max+1))
		_ = part.Close()
		if e != nil || int64(len(data)) > max {
			careerError(c, apperrors.NewValidationError("Upload field exceeds its size limit"))
			return
		}
		if name != "file" && !utf8.Valid(data) {
			careerError(c, apperrors.NewValidationError("Invalid upload text"))
			return
		}
		switch name {
		case "file":
			input.FileName = params["filename"]
			input.Content = data
		case "title":
			input.Title = string(data)
		case "company":
			input.Company = string(data)
		case "location":
			input.Location = string(data)
		case "idempotency_key":
			input.IdempotencyKey = string(data)
		case "expected_revision":
			input.ExpectedRevision, e = strconv.ParseInt(string(data), 10, 64)
			if e != nil || input.ExpectedRevision < 1 {
				careerError(c, apperrors.NewValidationError("Invalid expected_revision"))
				return
			}
		}
	}
	if _, e := io.Copy(io.Discard, c.Request.Body); e != nil {
		careerError(c, apperrors.NewValidationError("Oversized multipart upload"))
		return
	}
	if !seen["file"] || !seen["title"] || !seen["idempotency_key"] || (c.Param("id") != "" && !seen["expected_revision"]) || (c.Param("id") == "" && seen["expected_revision"]) {
		careerError(c, apperrors.NewValidationError("Missing or unexpected upload fields"))
		return
	}
	var value *types.CareerDocumentMutation
	if kind == types.CareerJob {
		value, err = h.service.UploadJobFile(c.Request.Context(), c.Param("id"), input)
	} else {
		value, err = h.service.UploadResume(c.Request.Context(), c.Param("id"), types.CareerResumeUpload{Title: input.Title, FileName: input.FileName, IdempotencyKey: input.IdempotencyKey, ExpectedRevision: input.ExpectedRevision, Content: input.Content})
	}
	status := http.StatusCreated
	if value != nil && value.Replayed {
		status = http.StatusOK
	}
	careerReply(c, status, value, err)
}
func (h *CareerDocumentHandler) Download(c *gin.Context) {
	careerSourceHeaders(c)
	version, content, err := h.service.DownloadForKind(c.Request.Context(), careerRouteKind(c), c.Param("id"), c.Param("version_id"))
	if err != nil {
		careerError(c, err)
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": version.FileName}))
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Data(http.StatusOK, version.MediaType, content)
}
func careerSourceJSON(c *gin.Context, target any) bool {
	if _, err := types.CareerScopeFromContext(c.Request.Context()); err != nil {
		careerError(c, err)
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 128*1024))
	trimmed := bytes.TrimSpace(body)
	if err != nil || !utf8.Valid(body) || len(trimmed) == 0 || trimmed[0] != '{' {
		careerError(c, apperrors.NewValidationError("Expected a JSON object no larger than 128 KiB"))
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(target); err != nil {
		careerError(c, apperrors.NewValidationError("Invalid or unknown JSON fields"))
		return false
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		careerError(c, apperrors.NewValidationError("Expected one JSON object"))
		return false
	}
	return true
}
