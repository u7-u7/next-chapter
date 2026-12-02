package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerDocumentRepository interface {
	List(context.Context, string, int, int) ([]*types.CareerDocument, int64, error)
	Get(context.Context, string, string) (*types.CareerDocumentDetail, error)
	Write(context.Context, types.CareerSourceWrite) (*types.CareerDocumentMutation, error)
	Download(context.Context, string, string) (*types.CareerDocumentVersion, []byte, error) // legacy resume-only wrapper
	DownloadForKind(ctx context.Context, kind, documentID, versionID string) (*types.CareerDocumentVersion, []byte, error)
	Delete(context.Context, string, string, int64) error
}
type CareerDocumentService interface {
	List(context.Context, string, int, int) ([]*types.CareerDocument, int64, error)
	Get(context.Context, string, string) (*types.CareerDocumentDetail, error)
	UploadResume(context.Context, string, types.CareerResumeUpload) (*types.CareerDocumentMutation, error)
	UploadJobFile(context.Context, string, types.CareerJobFileUpload) (*types.CareerDocumentMutation, error)
	WriteJob(context.Context, string, types.CareerJobWrite) (*types.CareerDocumentMutation, error)
	Download(context.Context, string, string) (*types.CareerDocumentVersion, []byte, error) // legacy resume-only wrapper
	DownloadForKind(ctx context.Context, kind, documentID, versionID string) (*types.CareerDocumentVersion, []byte, error)
	Delete(context.Context, string, string, int64) error
}
