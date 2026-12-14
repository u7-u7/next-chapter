import { compile } from 'html-to-text'
import type { NormalizedOpportunity } from './types.js'
import type { RecruitmentType } from '../../../shared/opportunities.js'

type UnknownRecord = Record<string, unknown>
const htmlText = compile({ wordwrap: false, preserveNewlines: true, limits: { maxInputLength: undefined, maxDepth: 128, maxChildNodes: 20000, ellipsis: '[来源文本超出解析层级]' }, selectors: [{ selector: 'script', format: 'skip' }, { selector: 'style', format: 'skip' }, { selector: 'img', format: 'skip' }, { selector: 'iframe', format: 'skip' }, { selector: 'object', format: 'skip' }, { selector: 'a', options: { ignoreHref: true } }] })
export function objectValue(value: unknown): UnknownRecord | null { return value && typeof value === 'object' && !Array.isArray(value) ? value as UnknownRecord : null }
export function stringValue(value: unknown): string { return typeof value === 'string' ? value.trim() : '' }
function parsed(value: unknown): unknown { if (typeof value !== 'string' || !value.trim()) return value; try { return JSON.parse(value) as unknown } catch { return value } }
export function jobText(value: unknown): string {
  const text = stringValue(value).replace(/\r\n?/g, '\n').replace(/\\r\\n/g, '\n').replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/g, '')
  const result = /<\/?(?:p|br|div|span|ul|ol|li|h[1-6]|script|style|img|iframe|object|a|table|tr|td)(?=[\s/>])/i.test(text) ? htmlText(text) : text
  if (result.includes('[来源文本超出解析层级]')) throw new Error('job_source_text_depth')
  return result.trim()
}
export function sourceDate(value: unknown): string | null {
  const text = stringValue(value)
  if (!text) return null
  const chinese = /^(\d{4})年(\d{1,2})月(\d{1,2})日$/.exec(text)
  if (chinese) {
    const year = Number(chinese[1]), month = Number(chinese[2]), day = Number(chinese[3]), check = new Date(Date.UTC(year, month - 1, day))
    return check.getUTCFullYear() === year && check.getUTCMonth() === month - 1 && check.getUTCDate() === day ? `${chinese[1]}-${chinese[2]?.padStart(2, '0')}-${chinese[3]?.padStart(2, '0')}T00:00:00+08:00` : null
  }
  return Number.isFinite(Date.parse(text)) ? text : null
}
export function jobSourceUrl(value: unknown): string | null {
  let text = stringValue(value)
  // Some publishers store the entire original URL percent-encoded, not just its path.
  for (let pass = 0; pass < 2 && /^https?%3a%2f%2f/i.test(text); pass++) {
    try { text = decodeURIComponent(text) } catch { return null }
  }
  if (!text || /[\\\x00-\x20\x7f]/.test(text)) return null
  try { const url = new URL(text); return url.protocol === 'https:' && !url.username && !url.password ? url.href : null } catch { return null }
}
function label(value: unknown): string {
  if (typeof value === 'string') return jobText(value)
  if (Array.isArray(value)) return value.map(label).filter(Boolean).join('、')
  const data = objectValue(value)
  return data ? label(data.name ?? data.i18n_name ?? data.en_name ?? data.label ?? data.value) : ''
}
export function titleRecruitmentType(title: string): RecruitmentType {
  // A role ending in 实习生 is explicit, unlike 实习生招聘负责人/导师/管理岗.
  if (/\bfresh grad(?:s|uates?)?\b/i.test(title)) return 'campus'
  const managesInterns = /(?:实习生|实习)[\s\-—–·/|（(【\[]*(?:招聘|招募|管理|项目|培养|带教)?(?:负责人|经理|主管|专员|导师|管理岗)/.test(title)
  if (!managesInterns && /(?:实习生|实习岗位|实习岗|\bintern(?:ship)?\b)(?:\s*$|\s*,|\s*[-—–·/|（(【\[])/i.test(title)) return 'internship'
  // Employer-authored bracket/prefix labels are explicit; years or HR/recruiter duties alone are not.
  if (/(?:^|[【[(（])\s*(?:(?:20)?\d{2}届[\s·-]*)?(?:校招|校园招聘)(?:[】)\]）\s·-]|$)/i.test(title)) return 'campus'
  if (/(?:^|[【[(（])\s*(?:社招|社会招聘)(?:[】)\]）\s·-]|$)/i.test(title)) return 'social'
  if (!managesInterns && /(?:^|[【[(（])\s*(?:实习|实习生|internship)(?:[】)\]）\s·-]|$)/i.test(title)) return 'internship'
  return 'unknown'
}
export function recruitmentType(row: UnknownRecord, raw: UnknownRecord): RecruitmentType {
  const ats = stringValue(row.ats_type)
  const explicit = [row.employment_type, raw.recruit_type, raw.recruitment_type, raw.recruitmentType, raw.recruitment_type_name, raw.job_subject, ...(['beisen', 'beisen_legacy'].includes(ats) ? [raw.category] : []), ...(ats === 'wintalent' ? [raw.project_name] : [])].map(label).filter(Boolean).join(' ')
  if (/\bintern(?:ship)?\b|实习生|实习招聘/i.test(explicit)) return 'internship'
  if (/\bcampus\b|\bgraduates?\b|校园招聘|校招|应届生招聘/i.test(explicit)) return 'campus'
  if (/\bexperienced\b|social recruitment|社会招聘|社招/i.test(explicit)) return 'social'
  const title = titleRecruitmentType(jobText(row.title))
  if (title !== 'unknown') return title
  const url = jobSourceUrl(row.url)
  if (ats === 'moka' && url) {
    const path = new URL(url).pathname
    if (path.startsWith('/campus-recruitment/')) return 'campus'
    if (path.startsWith('/social-recruitment/')) return 'social'
  }
  return 'unknown'
}
const chineseCities = ['北京', '上海', '天津', '重庆', '深圳', '广州', '杭州', '成都', '武汉', '南京', '苏州', '西安', '长沙', '郑州', '合肥', '厦门', '福州', '青岛', '济南', '宁波', '佛山', '东莞', '无锡', '常州', '南昌', '南宁', '昆明', '贵阳', '沈阳', '大连', '长春', '哈尔滨', '石家庄', '太原', '兰州', '海口', '珠海', '惠州', '中山']
function locationFields(row: UnknownRecord) {
  const structured = parsed(row.locations)
  const entries = Array.isArray(structured) ? structured : []
  const locations = entries.flatMap(item => { const data = objectValue(item); return data ? [label(data.city ?? data.name ?? data.label ?? data.location)] : typeof item === 'string' ? [jobText(item)] : [] }).filter(Boolean)
  const plain = jobText(row.location)
  const values = [...new Set([...locations, ...(plain ? [plain] : [])])]
  const sourceCountry = stringValue(row.country_iso).toUpperCase()
  const structuredCountries = entries.flatMap(item => {
    const data = objectValue(item)
    if (!data) return []
    const country = objectValue(data.country)
    return [label(data.country_iso ?? data.country_code ?? country?.code ?? data.country)].filter(Boolean)
  })
  // Preserve contradictory structured country evidence even when a misleading city says Beijing.
  for (const country of structuredCountries) if (!['CN', 'HK', 'MO', 'TW', '中国', '中国大陆'].includes(country.toUpperCase()) && !values.includes(country)) values.push(country)
  const codes = structuredCountries.map(country => country.toUpperCase())
  const allKnownCities = values.length > 0 && values.every(value => value.split(/[，,、;/|]/).map(part => part.trim()).filter(Boolean).every(part => chineseCities.some(city => part === city || part === `${city}市`) || ['中国', '中国大陆'].includes(part)))
  const known = sourceCountry || (codes.length && codes.every(country => country === codes[0]) && /^[A-Z]{2}$/.test(codes[0] ?? '') ? codes[0] : allKnownCities ? 'CN' : '')
  return { locations: values, country: known ?? '' }
}
function jobCategory(row: UnknownRecord, raw: UnknownRecord, title: string): string {
  const explicit = label(parsed(row.job_category)) || label(raw.job_category) || jobText(row.department)
  if (explicit) return explicit
  if (/算法|研发|开发|前端|后端|工程师|测试|运维|software|engineer|developer/i.test(title)) return '技术研发'
  if (/产品经理|product manager/i.test(title)) return '产品'
  if (/设计|designer/i.test(title)) return '设计'
  if (/运营|市场|营销|销售|marketing|sales/i.test(title)) return '运营与市场'
  return ''
}
export function normalizeStapply(row: UnknownRecord, snapshotAt: string | null): NormalizedOpportunity | null {
  const externalId = typeof row.global_id === 'string' ? row.global_id : ''
  const title = jobText(row.title), company = jobText(row.company), sourceUrl = jobSourceUrl(row.url)
  if (!externalId.trim() || /[\x00-\x1f\x7f]/.test(externalId) || !title || !company || !sourceUrl) return null
  const raw = objectValue(parsed(row.raw)) ?? {}, employmentType = jobText(row.employment_type)
  const parsedUrl = new URL(sourceUrl), ats = stringValue(row.ats_type), atsId = stringValue(row.ats_id)
  const googleDetail = ats === 'google' && !!atsId && parsedUrl.pathname.split('/').some(part => part.startsWith(atsId + '-'))
  const detail = ats !== 'jd' && (googleDetail || atsId && parsedUrl.pathname.split('/').includes(atsId) || /^#\/(?:job|job-detail)\/[^/?#]+/.test(parsedUrl.hash) || [...parsedUrl.searchParams.keys()].some(key => /^(?:job_?id|post_?id|jobPostId|jobAdId|gh_jid|requisitionId)$/i.test(key)) || /\/(?:position|job|post|detail)\/[^/]+\/?$/i.test(parsedUrl.pathname))
  return { externalId, title, company, ...locationFields(row), category: jobCategory(row, raw, title), recruitmentType: recruitmentType(row, raw), employmentType, salary: jobText(row.salary_summary), experience: jobText(row.experience), education: label(parsed(row.education_requirements)), description: jobText(row.description), requirements: '', sourceUrl, sourceLinkKind: detail ? 'detail' : 'board', availability: row.is_stale === true || String(row.is_stale).toLowerCase() === 'true' ? 'unknown' : 'active', postedAt: sourceDate(row.posted_at), sourceUpdatedAt: sourceDate(row.source_updated_at), fetchedAt: sourceDate(row.fetched_at), snapshotAt }
}
export function normalizeTencent(row: UnknownRecord, observedAt: string): NormalizedOpportunity | null {
  const externalId = stringValue(row.PostId), title = jobText(row.RecruitPostName)
  if (!/^\d+$/.test(externalId) || !title) return null
  const geography = locationFields({ location: row.LocationName, country_iso: row.CountryName === '中国' ? 'CN' : '' })
  return { externalId, title, company: '腾讯', ...geography, category: jobText(row.CategoryName), recruitmentType: 'unknown', employmentType: '', salary: '', experience: jobText(row.RequireWorkYearsName), education: '', description: jobText(row.Responsibility), requirements: jobText(row.Requirement), sourceUrl: `https://careers.tencent.com/jobdesc.html?postId=${encodeURIComponent(externalId)}`, sourceLinkKind: 'detail', availability: row.IsValid === true ? 'active' : 'unknown', postedAt: null, sourceUpdatedAt: sourceDate(row.LastUpdateTime), fetchedAt: observedAt, snapshotAt: observedAt }
}
