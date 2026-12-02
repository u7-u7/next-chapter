package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"math"
	"regexp"
	"strings"
	"testing"
)

type privateAuthority struct {
	interfaces.CareerNativePrivateRepository
	calls int
	fn    func(context.Context, []types.CareerNativeSourceSelection, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error) error
}

func (a *privateAuthority) WithAuthorizedSources(ctx context.Context, s []types.CareerNativeSourceSelection, fn func(*gorm.DB, []types.CareerNativeAuthorizedSource) error) error {
	a.calls++
	return a.fn(ctx, s, fn)
}
func sourceFixture() (types.CareerScope, types.CareerNativeAuthorizedSource) {
	scope := types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}
	text := "甲😀乙"
	hash := privateTextDigest(text)
	id, doc, version := uuid.NewString(), uuid.NewString(), uuid.NewString()
	basis := types.CareerStructureBasis{DocumentID: doc, VersionID: version, DocumentKind: "job", SourceSHA256: hash, TextSHA256: hash, SourceProvenance: "provided_job_text"}
	return scope, types.CareerNativeAuthorizedSource{Policy: types.CareerNativePolicy{ID: id, TenantID: 11, SubjectID: scope.SubjectID, Scope: types.CareerNativePrivateScope, Generation: 1, Status: "active"}, Binding: types.CareerNativeSourceBinding{PolicyID: id, Generation: 1, TenantID: 11, SubjectID: scope.SubjectID, DocumentID: doc, VersionID: version, DocumentKind: "job", SourceSHA256: hash, TextSHA256: hash, SourceProvenance: basis.SourceProvenance}, Source: types.CareerStructureSource{Basis: basis, Text: text}}
}
func TestPrivateKeywordMissingExtensionNeverSearchesOrWrites(t *testing.T) {
	native, mock := newKeywordTestRepository(t)
	scope, source := sourceFixture()
	authority := &privateAuthority{fn: func(_ context.Context, _ []types.CareerNativeSourceSelection, fn func(*gorm.DB, []types.CareerNativeAuthorizedSource) error) error {
		return fn(native.db, []types.CareerNativeAuthorizedSource{source})
	}}
	provider := NewCareerPrivateKeywordProvider(native.db, authority, CareerPrivateKeywordConfig{Enabled: true})
	mock.ExpectQuery(regexp.QuoteMeta(privateEncodingSQL)).WillReturnRows(sqlmock.NewRows([]string{"encoding"}).AddRow("UTF8"))
	mock.ExpectQuery(regexp.QuoteMeta(privateExtensionSQL)).WillReturnRows(sqlmock.NewRows([]string{"present"}).AddRow(false))
	result := provider.Inspect(context.Background())
	require.False(t, result.Available)
	require.Equal(t, "extension_unavailable", result.Reason)
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, scope.TenantID), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	mock.ExpectQuery(regexp.QuoteMeta(privateEncodingSQL)).WillReturnRows(sqlmock.NewRows([]string{"encoding"}).AddRow("UTF8"))
	mock.ExpectQuery(regexp.QuoteMeta(privateExtensionSQL)).WillReturnRows(sqlmock.NewRows([]string{"present"}).AddRow(false))
	matches, err := provider.Search(ctx, []types.CareerNativeSourceSelection{{PolicyID: source.Policy.ID, Generation: 1}}, "SECRET_QUERY_NOT_SENT_TO_SQL", 3)
	require.ErrorIs(t, err, ErrPrivateKeywordUnavailable)
	require.Nil(t, matches)
	require.Equal(t, 1, authority.calls)
	// SQL mock accepts only catalog probes, no user-query SQL or index INSERT/DDL.
}
func TestGlobalNativeBM25CannotClaimPrivateReadiness(t *testing.T) {
	native, mock := newKeywordTestRepository(t)
	mock.ExpectQuery(regexp.QuoteMeta(privateEncodingSQL)).WillReturnRows(sqlmock.NewRows([]string{"encoding"}).AddRow("UTF8"))
	mock.ExpectQuery(regexp.QuoteMeta(privateExtensionSQL)).WillReturnRows(sqlmock.NewRows([]string{"present"}).AddRow(true))
	mock.ExpectQuery(regexp.QuoteMeta(keywordScoreFunctionSQL)).WillReturnRows(sqlmock.NewRows([]string{"score_function"}).AddRow("paradedb.score"))
	mock.ExpectQuery(regexp.QuoteMeta(strings.Replace(privateScoreOwnershipSQL, "?", "$1", 1))).WithArgs("paradedb.score").WillReturnRows(sqlmock.NewRows([]string{"present"}).AddRow(true))
	mock.ExpectQuery(regexp.QuoteMeta(privateOperatorSQL)).WillReturnRows(sqlmock.NewRows([]string{"schema_name"}).AddRow("paradedb"))
	mock.ExpectQuery(regexp.QuoteMeta(privateIndexSQL)).WillReturnRows(sqlmock.NewRows([]string{"present"}).AddRow(true))
	got := inspectPrivateKeyword(context.Background(), native.db)
	require.False(t, got.Available)
	require.Equal(t, "owner_statistics_isolation_unverified", got.Reason)
	require.False(t, got.IndexPublication)
	require.False(t, got.NativeVector)
	require.False(t, got.Hybrid)
}
func TestPrivateKeywordAuthorityFailureAndDefaultOffDoNotProbe(t *testing.T) {
	native, _ := newKeywordTestRepository(t)
	authority := &privateAuthority{fn: func(context.Context, []types.CareerNativeSourceSelection, func(*gorm.DB, []types.CareerNativeAuthorizedSource) error) error {
		return types.ErrCareerForbidden
	}}
	provider := NewCareerPrivateKeywordProvider(native.db, authority, CareerPrivateKeywordConfig{})
	require.Equal(t, "disabled", provider.Inspect(context.Background()).Reason)
	_, err := provider.Search(context.Background(), nil, "query", 2)
	require.ErrorIs(t, err, ErrPrivateKeywordUnavailable)
	require.Zero(t, authority.calls)
	provider.enabled = true
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	_, err = provider.Search(ctx, []types.CareerNativeSourceSelection{{PolicyID: uuid.NewString(), Generation: 1}}, "query", 2)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
}
func TestPrivateKeywordSQLFiltersBeforeLimitAndBindsAllValues(t *testing.T) {
	scope, source := sourceFixture()
	query := "秘密 ' OR TRUE;--"
	sql, args, err := privateKeywordQuery(scope, []types.CareerNativeAuthorizedSource{source}, query, 5, "pgsearch.score", "public")
	require.NoError(t, err)
	require.NotContains(t, sql, query)
	require.NotContains(t, sql, scope.SubjectID)
	require.NotContains(t, sql, source.Policy.ID)
	require.Contains(t, sql, "FROM career_private.source_chunks AS c")
	require.Contains(t, sql, "JOIN career_native_source_policies")
	require.Contains(t, sql, "JOIN career_native_source_bindings")
	require.Less(t, strings.Index(sql, "WHERE c.tenant_id = ? AND c.subject_id = ?"), strings.Index(sql, "ORDER BY"))
	require.Less(t, strings.Index(sql, "c.policy_id = ? AND c.policy_generation = ?"), strings.Index(sql, "LIMIT"))
	require.Contains(t, sql, "c.content OPERATOR(public.|||) ?")
	require.NotContains(t, sql, "ILIKE")
	require.NotContains(t, sql, "search_path")
	require.Equal(t, []interface{}{scope.TenantID, scope.SubjectID, source.Policy.ID, int64(1), source.Binding.SourceSHA256, source.Binding.TextSHA256, query, 5}, args)
	_, _, err = privateKeywordQuery(scope, []types.CareerNativeAuthorizedSource{source}, query, 5, "pgsearch.score", "public);DROP TABLE x;--")
	require.Error(t, err)
	source.Policy.SubjectID = "web_user:bob"
	_, _, err = privateKeywordQuery(scope, []types.CareerNativeAuthorizedSource{source}, query, 5, "pgsearch.score", "public")
	require.Error(t, err)
}
func TestPrivateKeywordHydrationRechecksExactCodepointEvidence(t *testing.T) {
	scope, source := sourceFixture()
	row := privateKeywordRow{ID: 1, TenantID: scope.TenantID, SubjectID: scope.SubjectID, PolicyID: source.Policy.ID, PolicyGeneration: 1, SourceSHA256: source.Binding.SourceSHA256, TextSHA256: source.Binding.TextSHA256, SpanStart: 1, SpanEnd: 2, Content: "😀", ChunkSHA256: privateTextDigest("😀"), Score: 1.25}
	got, err := hydratePrivateKeywords(scope, []types.CareerNativeAuthorizedSource{source}, []privateKeywordRow{row})
	require.NoError(t, err)
	require.Equal(t, "😀", got[0].Quote)
	raw, err := json.Marshal(got[0])
	require.NoError(t, err)
	require.JSONEq(t, "{}", string(raw))
	require.NotContains(t, fmt.Sprintf("%#v", got[0]), "😀")
	for _, mutate := range []func(*privateKeywordRow){func(r *privateKeywordRow) { r.SubjectID = "web_user:bob" }, func(r *privateKeywordRow) { r.PolicyID = uuid.NewString() }, func(r *privateKeywordRow) { r.PolicyGeneration = 2 }, func(r *privateKeywordRow) { r.SourceSHA256 = strings.Repeat("0", 64) }, func(r *privateKeywordRow) { r.TextSHA256 = strings.Repeat("0", 64) }, func(r *privateKeywordRow) { r.SpanStart = 0 }, func(r *privateKeywordRow) { r.Content = "甲"; r.ChunkSHA256 = privateTextDigest("甲") }, func(r *privateKeywordRow) { r.Score = math.NaN() }, func(r *privateKeywordRow) { r.ChunkSHA256 = strings.Repeat("0", 64) }} {
		changed := row
		mutate(&changed)
		got, err = hydratePrivateKeywords(scope, []types.CareerNativeAuthorizedSource{source}, []privateKeywordRow{changed})
		require.Error(t, err)
		require.Nil(t, got)
	}
	source.Source.Text = "已变更"
	_, err = hydratePrivateKeywords(scope, []types.CareerNativeAuthorizedSource{source}, []privateKeywordRow{row})
	require.Error(t, err)
}

func TestPrivateKeywordRejectsNonUTF8BeforeExtensionProbe(t *testing.T) {
	native, mock := newKeywordTestRepository(t)
	mock.ExpectQuery(regexp.QuoteMeta(privateEncodingSQL)).WillReturnRows(sqlmock.NewRows([]string{"encoding"}).AddRow("SQL_ASCII"))
	got := inspectPrivateKeyword(context.Background(), native.db)
	require.False(t, got.Available)
	require.Equal(t, "database_encoding_unavailable", got.Reason)
}
func TestPrivateSearchCannotQueryEvenWithAllCatalogObjects(t *testing.T) {
	native, mock := newKeywordTestRepository(t)
	scope, source := sourceFixture()
	authority := &privateAuthority{fn: func(_ context.Context, _ []types.CareerNativeSourceSelection, fn func(*gorm.DB, []types.CareerNativeAuthorizedSource) error) error {
		return fn(native.db, []types.CareerNativeAuthorizedSource{source})
	}}
	provider := NewCareerPrivateKeywordProvider(native.db, authority, CareerPrivateKeywordConfig{Enabled: true})
	mock.ExpectQuery(regexp.QuoteMeta(privateEncodingSQL)).WillReturnRows(sqlmock.NewRows([]string{"encoding"}).AddRow("UTF8"))
	mock.ExpectQuery(regexp.QuoteMeta(privateExtensionSQL)).WillReturnRows(sqlmock.NewRows([]string{"present"}).AddRow(true))
	mock.ExpectQuery(regexp.QuoteMeta(keywordScoreFunctionSQL)).WillReturnRows(sqlmock.NewRows([]string{"score_function"}).AddRow("paradedb.score"))
	mock.ExpectQuery(regexp.QuoteMeta(strings.Replace(privateScoreOwnershipSQL, "?", "$1", 1))).WithArgs("paradedb.score").WillReturnRows(sqlmock.NewRows([]string{"present"}).AddRow(true))
	mock.ExpectQuery(regexp.QuoteMeta(privateOperatorSQL)).WillReturnRows(sqlmock.NewRows([]string{"schema_name"}).AddRow("paradedb"))
	mock.ExpectQuery(regexp.QuoteMeta(privateIndexSQL)).WillReturnRows(sqlmock.NewRows([]string{"present"}).AddRow(true))
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, scope.TenantID), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	got, err := provider.Search(ctx, []types.CareerNativeSourceSelection{{PolicyID: source.Policy.ID, Generation: 1}}, "SECRET_QUERY_MUST_NOT_EXECUTE", 5)
	require.ErrorIs(t, err, ErrPrivateKeywordUnavailable)
	require.Nil(t, got)
	// No query matching source_chunks retrieval is expected: all catalog objects
	// being present still does not prove owner-isolated native index statistics.
}
