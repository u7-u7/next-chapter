package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerparser"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type careerDocumentService struct {
	repo interfaces.CareerDocumentRepository
}

func NewCareerDocumentService(repo interfaces.CareerDocumentRepository) interfaces.CareerDocumentService {
	return &careerDocumentService{repo: repo}
}
func (s *careerDocumentService) List(ctx context.Context, kind string, limit, offset int) ([]*types.CareerDocument, int64, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, 0, err
	}
	if !careerDocumentKind(kind) {
		return nil, 0, types.ErrCareerNotFound
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, careerValidation("pagination", "outside supported range")
	}
	return s.repo.List(ctx, kind, limit, offset)
}
func (s *careerDocumentService) Get(ctx context.Context, kind, id string) (*types.CareerDocumentDetail, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	id, err := careerDocumentID(id)
	if err != nil || !careerDocumentKind(kind) {
		return nil, types.ErrCareerNotFound
	}
	return s.repo.Get(ctx, kind, id)
}
func (s *careerDocumentService) UploadResume(ctx context.Context, id string, input types.CareerResumeUpload) (*types.CareerDocumentMutation, error) {
	return s.uploadFile(ctx, types.CareerResume, id, types.CareerJobFileUpload{Title: input.Title, FileName: input.FileName, IdempotencyKey: input.IdempotencyKey, ExpectedRevision: input.ExpectedRevision, Content: input.Content})
}
func (s *careerDocumentService) UploadJobFile(ctx context.Context, id string, input types.CareerJobFileUpload) (*types.CareerDocumentMutation, error) {
	return s.uploadFile(ctx, types.CareerJob, id, input)
}
func (s *careerDocumentService) uploadFile(ctx context.Context, kind, id string, input types.CareerJobFileUpload) (*types.CareerDocumentMutation, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	var err error
	if id != "" {
		if id, err = careerDocumentID(id); err != nil {
			return nil, err
		}
		if input.ExpectedRevision < 1 {
			return nil, careerValidation("expected_revision", "must be positive")
		}
	} else if input.ExpectedRevision != 0 {
		return nil, careerValidation("expected_revision", "must be omitted for creation")
	}
	if err = careerText("title", &input.Title, 120, true); err != nil {
		return nil, err
	}
	if kind == types.CareerJob {
		if err = careerText("company", &input.Company, 120, false); err != nil {
			return nil, err
		}
		if err = careerText("location", &input.Location, 120, false); err != nil {
			return nil, err
		}
	}
	if err = careerFileName(input.FileName); err != nil {
		return nil, err
	}
	key, err := careerRequestKey(input.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(input.FileName))
	fileType := strings.TrimPrefix(ext, ".")
	mediaType := "application/pdf"
	if fileType == "docx" {
		mediaType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	} else if fileType != "pdf" {
		return nil, careerValidation("file", "only PDF and DOCX are supported")
	}
	if err = careerparser.Validate(input.Content, fileType); err != nil {
		return nil, careerValidation("file", "unsupported, unsafe, invalid or oversized PDF/DOCX")
	}
	command := types.CareerSourceWrite{Kind: kind, DocumentID: id, Title: input.Title, Company: input.Company, Location: input.Location, FileName: input.FileName, MediaType: mediaType, SourceKind: "file", RequestKey: key, ExpectedRevision: input.ExpectedRevision, Content: input.Content}
	careerFingerprint(&command)
	return s.repo.Write(ctx, command)
}
func (s *careerDocumentService) WriteJob(ctx context.Context, id string, input types.CareerJobWrite) (*types.CareerDocumentMutation, error) {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, err
	}
	expected := int64(0)
	var err error
	if id != "" {
		if id, err = careerDocumentID(id); err != nil {
			return nil, err
		}
		if input.ExpectedRevision == nil || *input.ExpectedRevision < 1 {
			return nil, careerValidation("expected_revision", "must be positive")
		}
		expected = *input.ExpectedRevision
	} else if input.ExpectedRevision != nil {
		return nil, careerValidation("expected_revision", "must be omitted for creation")
	}
	for _, rule := range []struct {
		name     string
		value    *string
		required bool
	}{{"title", &input.Title, true}, {"company", &input.Company, false}, {"location", &input.Location, false}} {
		if err = careerText(rule.name, rule.value, 120, rule.required); err != nil {
			return nil, err
		}
	}
	if err = careerText("text", &input.Text, 20000, true); err != nil {
		return nil, err
	}
	key, err := careerRequestKey(input.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	command := types.CareerSourceWrite{Kind: types.CareerJob, DocumentID: id, Title: input.Title, Company: input.Company, Location: input.Location, FileName: "", MediaType: "text/plain; charset=utf-8", SourceKind: "manual", RequestKey: key, ExpectedRevision: expected, Content: []byte(input.Text)}
	careerFingerprint(&command)
	return s.repo.Write(ctx, command)
}
func (s *careerDocumentService) Download(ctx context.Context, id, versionID string) (*types.CareerDocumentVersion, []byte, error) {
	return s.DownloadForKind(ctx, types.CareerResume, id, versionID)
}
func (s *careerDocumentService) DownloadForKind(ctx context.Context, kind, id, versionID string) (*types.CareerDocumentVersion, []byte, error) {
	if !careerDocumentKind(kind) {
		return nil, nil, types.ErrCareerNotFound
	}

	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return nil, nil, err
	}
	id, err := careerDocumentID(id)
	if err != nil {
		return nil, nil, err
	}
	versionID, err = careerDocumentID(versionID)
	if err != nil {
		return nil, nil, err
	}
	return s.repo.DownloadForKind(ctx, kind, id, versionID)
}
func (s *careerDocumentService) Delete(ctx context.Context, kind, id string, expected int64) error {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return err
	}
	id, err := careerDocumentID(id)
	if err != nil || !careerDocumentKind(kind) {
		return types.ErrCareerNotFound
	}
	if expected < 1 {
		return careerValidation("expected_revision", "must be positive")
	}
	return s.repo.Delete(ctx, kind, id, expected)
}
func careerDocumentKind(kind string) bool {
	return kind == types.CareerResume || kind == types.CareerJob
}
func careerDocumentID(value string) (string, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return "", types.ErrCareerNotFound
	}
	return id.String(), nil
}
func careerRequestKey(value string) (string, error) {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return "", careerValidation("idempotency_key", "must be a nonzero UUID")
	}
	sum := sha256.Sum256([]byte(id.String()))
	return hex.EncodeToString(sum[:]), nil
}
func careerFileName(value string) error {
	if value == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > 180 || strings.ContainsAny(value, "/\\") || value == "." || value == ".." || strings.TrimSpace(value) != value {
		return careerValidation("file", "invalid file name")
	}
	for _, r := range value {
		if unicode.IsControl(r) || r == '\u202e' || r == '\u202d' || r == '\u202a' || r == '\u202b' || r == '\u202c' {
			return careerValidation("file", "invalid file name")
		}
	}
	return nil
}
func careerFingerprint(input *types.CareerSourceWrite) {
	sum := sha256.Sum256(input.Content)
	input.SHA256 = hex.EncodeToString(sum[:])
	// Canonical structured serialization avoids concatenation ambiguity. No source bytes logged.
	value, _ := json.Marshal([]any{input.Kind, input.DocumentID, input.Title, input.Company, input.Location, input.FileName, input.MediaType, input.SourceKind, input.ExpectedRevision, input.SHA256})
	digest := sha256.Sum256(value)
	input.Fingerprint = hex.EncodeToString(digest[:])
}
