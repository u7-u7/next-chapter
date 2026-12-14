import type { Opportunity, OpportunityDetail, OpportunityPage, OpportunityQuery } from '../../../shared/opportunities.js'
import { explainMatch, type RecommendationProfile } from './matches.js'

// Keep ranking work independent of the total number of stored postings.
export const laneSize = 320
const priority = { active: 0, unknown: 1, missing: 2, closed: 3 }

export function recommendationPage(
  candidates: OpportunityDetail[], profile: RecommendationProfile, query: OpportunityQuery, limited: boolean, now = Date.now(),
): OpportunityPage {
  const ranked = candidates.flatMap(({ description, requirements, ...job }) => {
    const recommendation = explainMatch(profile, job, requirements, description, now)
    return recommendation ? [{ ...job, matches: recommendation.matches, recommendation }] : []
  }).sort((a, b) => priority[a.availability] - priority[b.availability] ||
    b.recommendation.points - a.recommendation.points || a.id.localeCompare(b.id))

  // Group only across sources. Saved or favorite links are personal receipts.
  const groups = new Map<string, Opportunity[]>()
  const grouped = new Set<string>()
  if (!query.favoriteOnly && !query.savedOnly && !query.sourceId) {
    for (const job of ranked) {
      if (!job.locations.length) continue
      const key = JSON.stringify([job.company.trim().toLowerCase(), job.title.trim().toLowerCase(), [...job.locations].sort(), job.recruitmentType])
      const group = groups.get(key) ?? []
      group.push(job)
      groups.set(key, group)
    }
    for (const [first, ...others] of groups.values()) {
      if (!others.some(other => other.sourceId !== first.sourceId)) continue
      first.alternatives = others.map(({ id, sourceName, sourceLinkKind, sourceUrl, availability }) => {
        grouped.add(id)
        return { id, sourceName, sourceLinkKind, sourceUrl, availability }
      })
    }
  }
  const jobs = ranked.filter(job => !grouped.has(job.id))
  const { page, pageSize } = query
  return { page, pageSize, total: jobs.length, items: jobs.slice((page - 1) * pageSize, page * pageSize),
    recommendation: { preferred: profile.preferred, candidates: candidates.length, limited } }
}
