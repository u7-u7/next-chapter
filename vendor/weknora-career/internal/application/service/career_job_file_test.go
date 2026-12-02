package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCareerJobFileUploadPreservesFileProvenanceAndResumeFingerprint(t *testing.T) {
	spy := &careerDocumentSpy{}
	s := NewCareerDocumentService(spy)
	ctx := careerServiceContext()
	key := uuid.NewString()
	content := []byte("%PDF-1.7 synthetic file JD")
	in := types.CareerJobFileUpload{Title: "岗位文件", Company: "公司", Location: "杭州", FileName: "jd.pdf", IdempotencyKey: key, Content: content}
	_, e := s.UploadJobFile(ctx, "", in)
	require.NoError(t, e)
	require.Equal(t, types.CareerJob, spy.last.Kind)
	require.Equal(t, "file", spy.last.SourceKind)
	require.Equal(t, content, spy.last.Content)
	require.Equal(t, "公司", spy.last.Company)
	jobFingerprint := spy.last.Fingerprint
	_, e = s.UploadResume(ctx, "", types.CareerResumeUpload{Title: in.Title, FileName: in.FileName, IdempotencyKey: key, Content: content})
	require.NoError(t, e)
	require.Equal(t, types.CareerResume, spy.last.Kind)
	require.NotEqual(t, jobFingerprint, spy.last.Fingerprint)
	before := spy.calls
	_, e = s.UploadJobFile(context.Background(), "", in)
	require.Error(t, e)
	require.Equal(t, before, spy.calls)
	in.ExpectedRevision = 1
	_, e = s.UploadJobFile(ctx, "", in)
	require.Error(t, e)
	in.ExpectedRevision = 0
	_, e = s.UploadJobFile(ctx, uuid.NewString(), in)
	require.Error(t, e)
}
func TestCareerExtractionLegacyFingerprintExactGoldenAndJobTag(t *testing.T) {
	in := types.CareerExtractionCreate{DocumentKind: types.CareerResume, DocumentID: "00000000-0000-4000-8000-000000000001", VersionID: "00000000-0000-4000-8000-000000000002", ParserVersion: "career-private-docreader/v1"}
	require.Equal(t, "5882cc40e4e9ce98b862807c2a9b522d9b5581569218149400aae5c93e315f21", extractionFingerprint(in))
	legacy := in
	legacy.DocumentKind = ""
	require.Equal(t, extractionFingerprint(in), extractionFingerprint(legacy), "digest compatibility does not authorize repository empty-kind admission")
	in.DocumentKind = types.CareerJob
	require.NotEqual(t, extractionFingerprint(legacy), extractionFingerprint(in))
}
func TestCareerExtractionKindIsTrustedAndRetryInheritsParent(t *testing.T) {
	repo := &extractionRepoDouble{run: &types.CareerExtractionRun{DocumentKind: types.CareerJob, ID: uuid.NewString(), DocumentID: uuid.NewString(), VersionID: uuid.NewString(), Status: types.CareerExtractionQueued, ParserVersion: "career-private-docreader/v1"}}
	svc := NewCareerExtractionServiceWithParser(repo, &extractionQueueDouble{}, &extractionParserDouble{configured: true})
	ctx := careerServiceContext()
	body := types.CareerExtractionWrite{IdempotencyKey: uuid.NewString()}
	_, e := svc.StartForKind(ctx, "fake", repo.run.DocumentID, repo.run.VersionID, body)
	require.Error(t, e)
	require.Zero(t, repo.createCalls)
	_, e = svc.StartForKind(ctx, types.CareerJob, repo.run.DocumentID, repo.run.VersionID, body)
	require.NoError(t, e)
	require.Equal(t, types.CareerJob, repo.command.DocumentKind)
	repo.run.Status = types.CareerExtractionCancelled
	repo.run.ErrorCode = "cancelled"
	repo.run.Attempt = 1
	_, e = svc.Retry(ctx, repo.run.ID, types.CareerExtractionWrite{IdempotencyKey: uuid.NewString()})
	require.NoError(t, e)
	require.Equal(t, types.CareerJob, repo.command.DocumentKind)
	_, e = svc.Start(ctx, uuid.NewString(), uuid.NewString(), body)
	require.NoError(t, e)
	require.Equal(t, types.CareerResume, repo.command.DocumentKind)
}
