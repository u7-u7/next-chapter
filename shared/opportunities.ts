export const recommendationFocuses = ['软件研发', '数据与算法', '测试与运维', '产品与设计', '运营与市场', '销售与服务', '采购与物流', '人事与行政', '财会与法务', '工程与制造', '医药与健康', '教育与语言'] as const
export type RecommendationFocus = typeof recommendationFocuses[number]
export interface Recommendation { points: number; matches: string[]; reasons: string[]; checks: string[] }
export interface RecommendationSummary { preferred: RecommendationFocus[]; candidates: number; limited: boolean }
export type RecruitmentType = 'social' | 'campus' | 'internship' | 'unknown'
export type OpportunityAvailability = 'active' | 'unknown' | 'missing' | 'closed'
export interface OpportunitySource {
  id: string; name: string; homepage: string; kind: 'official' | 'open-data'; license: string
  status: 'idle' | 'syncing' | 'ready' | 'partial' | 'failed'; total: number; active: number; companies: number
  generation: number; snapshotAt: string | null; lastAttemptAt: string | null; lastSuccessAt: string | null; error: string | null
}
export interface OpportunityBookmark {
  state: 'pending' | 'ready' | 'failed'; documentId: string | null; applicationId: string | null
  importedRevision: number; error: string | null; updatedAt: string
}
export interface Opportunity {
  id: string; sourceId: string; sourceName: string; title: string; company: string
  locations: string[]; country: string; category: string; recruitmentType: RecruitmentType; employmentType: string
  salary: string; experience: string; education: string; summary: string; sourceUrl: string; sourceLinkKind: 'detail' | 'board'
  availability: OpportunityAvailability; revision: number; postedAt: string | null; sourceUpdatedAt: string | null
  fetchedAt: string | null; snapshotAt: string | null; firstSeenAt: string; lastSeenAt: string; updatedAt: string
  bookmark: OpportunityBookmark | null
  favorite?: boolean; favoriteUpdated?: boolean; matches?: string[]; recommendation?: Recommendation
  alternatives?: Pick<Opportunity, 'id' | 'sourceName' | 'sourceUrl' | 'sourceLinkKind' | 'availability'>[]
}
export interface OpportunityDetail extends Opportunity { description: string; requirements: string; documentStatus?: 'stored' | 'processing' | 'ready' | 'failed' }
export interface OpportunityQuery {
  // country is legacy input only; the public catalog always applies the China work-location scope.
  q?: string; country?: string; location?: string; company?: string; category?: string; recruitmentType?: RecruitmentType
  sourceId?: string; availability?: OpportunityAvailability | 'all' | 'open'; savedOnly?: boolean; favoriteOnly?: boolean
  salary?: string; experience?: string; education?: string; resumeId?: string; focus?: RecommendationFocus; changedSince?: string; page: number; pageSize: number
}
export interface OpportunityPage { items: Opportunity[]; total: number; page: number; pageSize: number; canonicalLocation?: string; recommendation?: RecommendationSummary }
export interface OpportunityOverview { total: number; active: number; companies: number; saved: number; sources: OpportunitySource[] }
export interface OpportunityFacet { value: string; count: number }
// countries remains empty for older clients. locations are distinct canonical Chinese city names.
export interface OpportunityFilters { countries: OpportunityFacet[]; companies: OpportunityFacet[]; locations: OpportunityFacet[]; categories: OpportunityFacet[]; recruitmentTypes: OpportunityFacet[] }
export interface OpportunityJoinResult { bookmark: OpportunityBookmark; created: boolean }

export interface CatalogSearch {
  id: string; criteria: Omit<OpportunityQuery, 'page' | 'pageSize' | 'resumeId' | 'focus' | 'changedSince'>
  subscribed: boolean; seenAt: string; updates: number
}
export interface CatalogWatchlist { searches: CatalogSearch[]; favoriteUpdates: number; checkedAt: string }
