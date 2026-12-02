package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type careerDocumentSpy struct {
	calls int
	last  types.CareerSourceWrite
}

func (s *careerDocumentSpy) List(context.Context, string, int, int) ([]*types.CareerDocument, int64, error) {
	s.calls++
	return nil, 0, nil
}
func (s *careerDocumentSpy) Get(context.Context, string, string) (*types.CareerDocumentDetail, error) {
	s.calls++
	return nil, nil
}
func (s *careerDocumentSpy) Write(_ context.Context, input types.CareerSourceWrite) (*types.CareerDocumentMutation, error) {
	s.calls++
	s.last = input
	return nil, nil
}
func (s *careerDocumentSpy) Download(context.Context, string, string) (*types.CareerDocumentVersion, []byte, error) {
	s.calls++
	return nil, nil, nil
}
func (s *careerDocumentSpy) DownloadForKind(ctx context.Context, kind, id, version string) (*types.CareerDocumentVersion, []byte, error) {
	return s.Download(ctx, id, version)
}
func (s *careerDocumentSpy) Delete(context.Context, string, string, int64) error {
	s.calls++
	return nil
}
func TestCareerDocumentsServiceValidationAndFingerprints(t *testing.T) {
	spy := &careerDocumentSpy{}
	svc := NewCareerDocumentService(spy)
	ctx := careerServiceContext()
	key := uuid.NewString()
	input := types.CareerJobWrite{Title: "  后端开发  ", Company: " 合成公司 ", Text: " 原始要求 ", IdempotencyKey: key}
	_, err := svc.WriteJob(ctx, "", input)
	require.NoError(t, err)
	require.Equal(t, "后端开发", spy.last.Title)
	require.Equal(t, "合成公司", spy.last.Company)
	require.Equal(t, []byte("原始要求"), spy.last.Content)
	require.Len(t, spy.last.RequestKey, 64)
	require.NotEqual(t, key, spy.last.RequestKey)
	first := spy.last.Fingerprint
	_, err = svc.WriteJob(ctx, "", input)
	require.NoError(t, err)
	require.Equal(t, first, spy.last.Fingerprint)
	input.Title = "different"
	_, err = svc.WriteJob(ctx, "", input)
	require.NoError(t, err)
	require.NotEqual(t, first, spy.last.Fingerprint)
	revision := int64(1)
	input.ExpectedRevision = &revision
	_, err = svc.WriteJob(ctx, "", input)
	require.Error(t, err)
	input.ExpectedRevision = nil
	_, err = svc.WriteJob(ctx, uuid.NewString(), input)
	require.Error(t, err)
	input.ExpectedRevision = &revision
	_, err = svc.WriteJob(ctx, uuid.NewString(), input)
	require.NoError(t, err)
	for _, bad := range []types.CareerJobWrite{{Title: "", Text: "text", IdempotencyKey: key}, {Title: strings.Repeat("字", 121), Text: "text", IdempotencyKey: key}, {Title: "job", Company: strings.Repeat("x", 121), Text: "text", IdempotencyKey: key}, {Title: "job", Text: strings.Repeat("字", 20001), IdempotencyKey: key}, {Title: "job", Text: "text\x00", IdempotencyKey: key}, {Title: "job", Text: "text", IdempotencyKey: uuid.Nil.String()}, {Title: "job", Text: "text", IdempotencyKey: "not-uuid"}} {
		before := spy.calls
		_, err = svc.WriteJob(ctx, "", bad)
		require.Error(t, err)
		require.Equal(t, before, spy.calls)
	}
	upload := types.CareerResumeUpload{Title: "简历", FileName: "合成.PDF", IdempotencyKey: key, Content: []byte("%PDF-1.7")}
	_, err = svc.UploadResume(ctx, "", upload)
	require.NoError(t, err)
	require.Equal(t, "application/pdf", spy.last.MediaType)
	require.Equal(t, "file", spy.last.SourceKind)
	for _, name := range []string{"../x.pdf", `C:\x.pdf`, "x\x00.pdf", "x\u202e.pdf", " x.pdf", "x.exe"} {
		upload.FileName = name
		before := spy.calls
		_, err = svc.UploadResume(ctx, "", upload)
		require.Error(t, err)
		require.Equal(t, before, spy.calls)
	}
}
func TestCareerDocumentsServiceDeniesUnscopedCalls(t *testing.T) {
	spy := &careerDocumentSpy{}
	svc := NewCareerDocumentService(spy)
	ctx := context.Background()
	_, _, err := svc.List(ctx, types.CareerResume, 50, 0)
	require.Error(t, err)
	_, err = svc.Get(ctx, types.CareerResume, uuid.NewString())
	require.Error(t, err)
	_, err = svc.UploadResume(ctx, "", types.CareerResumeUpload{})
	require.Error(t, err)
	_, err = svc.WriteJob(ctx, "", types.CareerJobWrite{})
	require.Error(t, err)
	_, _, err = svc.Download(ctx, uuid.NewString(), uuid.NewString())
	require.Error(t, err)
	require.Error(t, svc.Delete(ctx, types.CareerResume, uuid.NewString(), 1))
	require.Zero(t, spy.calls)
}
