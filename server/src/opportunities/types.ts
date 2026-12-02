import type { OpportunityAvailability, RecruitmentType } from '../../../shared/opportunities.js'

export interface NormalizedOpportunity {
  externalId: string; title: string; company: string; locations: string[]; country: string; category: string
  recruitmentType: RecruitmentType; employmentType: string; salary: string; experience: string; education: string
  description: string; requirements: string; sourceUrl: string; sourceLinkKind: 'detail' | 'board'
  availability: OpportunityAvailability; postedAt: string | null; sourceUpdatedAt: string | null
  fetchedAt: string | null; snapshotAt: string | null
}
export interface OpportunitySnapshot {
  jobs: NormalizedOpportunity[]; snapshotAt: string | null; complete: boolean
  expectedCount: number | null; receivedCount: number; warnings: string[]
}
export interface OpportunitySourceDefinition {
  id: string; name: string; homepage: string; kind: 'official' | 'open-data'; license: string
  fetch: (signal: AbortSignal) => Promise<OpportunitySnapshot>
}
