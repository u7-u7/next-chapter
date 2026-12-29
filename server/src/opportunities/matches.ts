// Only dictionary terms leave the resume reader. Neither full text nor extracted
// lines, names, arbitrary keywords or contact information reach catalog SQL.
import type { Opportunity, Recommendation, RecommendationFocus } from '../../../shared/opportunities.js'
import { compareYears, experienceYears } from '../../../shared/experience-years.js'

const fields: Record<RecommendationFocus, string[]> = {
  '软件研发': ['前端', '后端', '软件开发', '程序员', '全栈', '移动开发', '嵌入式', '微服务', 'Java', 'JavaScript', 'TypeScript', 'Node.js', 'Go', 'C++', 'C#', 'Rust', 'Swift', 'Kotlin', 'React', 'Vue', 'Spring', 'Redis', 'MySQL', 'PostgreSQL', 'Android', 'iOS'],
  '数据与算法': ['数据分析', '数据治理', '数据仓库', '数据科学', '数据挖掘', '算法', '机器学习', '深度学习', '大模型', '自然语言处理', '计算机视觉', '推荐系统', '人工智能', 'Python', 'SQL', 'Spark', 'Hadoop', 'PyTorch', 'TensorFlow', 'Tableau', 'Power BI'],
  '测试与运维': ['软件测试', '测试开发', '自动化测试', '运维', '信息安全', '网络安全', '云计算', 'Linux', 'Docker', 'Kubernetes', 'DevOps'],
  '产品与设计': ['产品经理', '用户研究', '需求分析', '产品设计', '交互设计', '平面设计', '视觉设计', '工业设计', '用户体验', 'UI', 'UX', 'Figma', 'Photoshop'],
  '运营与市场': ['用户运营', '内容运营', '运营', '新媒体', '电商', '市场营销', '品牌推广', '广告投放', '增长', '直播', '短视频', '文案', '策划', '社群', 'SEO'],
  '销售与服务': ['客户成功', '销售', '售前', '售后', '客服', '客户经理', '渠道', '商务拓展', '门店', '零售', '酒店', '餐饮', 'CRM'],
  '采购与物流': ['供应链', '采购', '物流', '仓储', '运输', '外贸', '进出口', '跟单'],
  '人事与行政': ['人力资源', '行政', '招聘', '薪酬', '员工关系', '人事', '文秘', 'HRBP'],
  '财会与法务': ['财务分析', '财务', '会计', '审计', '出纳', '税务', '金融', '风控', '法务', '律师', '合规', '银行', '投资'],
  '工程与制造': ['机械设计', '电气工程', '土木工程', '硬件', '施工', '造价', '建筑', '质量管理', '工艺', '生产管理', '制造', '自动化', '材料工程', '化工', '模具', 'AutoCAD', 'PLC'],
  '医药与健康': ['生物医药', '临床', '护理', '医生', '药学', '医疗器械', '公共卫生', '制药'],
  '教育与语言': ['教师', '教学', '教育', '教研', '培训师', '翻译', '课程设计', '编辑'],
}
const aliases: Record<string, string[]> = {
  '前端': ['frontend', 'front-end'], '后端': ['backend', 'back-end', '服务端'], '软件开发': ['软件工程师', 'software engineer', '软件研发'],
  '软件测试': ['QA Engineer', 'Quality Assurance Engineer', '软件质量保障'], '测试开发': ['测试工程师', '测开', 'SDET'],
  '自动化测试': ['测试自动化', '自动化回归测试'], '运维': ['SRE'], '质量管理': ['品质管理', '质量工程师'],
  '产品经理': ['product manager'], '用户体验': ['user experience'], '电商': ['电子商务', 'e-commerce'],
  '市场营销': ['市场推广', 'marketing'], '人力资源': ['HR', 'human resources'], '销售': ['sales'], '客户成功': ['customer success'],
  '供应链': ['supply chain'], '护理': ['护士'], '教师': ['老师'], '财务': ['finance'], '会计': ['accounting'],
  '机械设计': ['机械工程师'], '电气工程': ['电气设计'], '大模型': ['大语言模型', 'LLM'], '自然语言处理': ['NLP'],
  '人工智能': ['AI'], '机器学习': ['machine learning'], '数据分析': ['data analyst', 'data analysis'], '数据仓库': ['数仓'],
  'Kubernetes': ['K8s'], 'Go': ['Golang'], 'JavaScript': ['JS'], 'TypeScript': ['TS'], 'Node.js': ['NodeJS'],
  'Vue': ['Vue.js', 'Vue3', 'Vue2'], 'React': ['React.js', 'ReactJS'], 'Spring': ['SpringBoot'], 'PostgreSQL': ['Postgres'],
}
const dictionary = [...Object.values(fields).flat(), '项目管理', 'Excel', 'ERP', 'SaaS', '英语', '日语', 'PMP']
const variants = (skill: string) => [skill, ...(aliases[skill] ?? [])]
const canonical = new Map(dictionary.flatMap(skill => variants(skill).map(term => [term.toLowerCase(), skill] as const)))
const escapeTerm = (term: string) => term.replace(/[.+]/g, '\\$&')
function pattern(term: string) {
  const literal = escapeTerm(term)
  return /^[a-z]/i.test(term) ? '(?<![a-z0-9_])' + literal + '(?![a-z0-9_])' : literal
}
const matcher = new RegExp([...canonical.keys()].sort((a, b) => b.length - a.length).map(pattern).join('|'), 'gi')
function terms(text: string) {
  const counts = new Map<string, number>()
  for (const token of text.normalize('NFKC').toLowerCase().match(matcher) ?? []) {
    const skill = canonical.get(token)!
    counts.set(skill, (counts.get(skill) ?? 0) + 1)
  }
  return counts
}

export function resumeSkills(text: string) {
  const counts = terms(text)
  return dictionary.filter(skill => counts.has(skill)).sort((a, b) =>
    counts.get(b)! - counts.get(a)! || Number(/^[a-z]/i.test(a)) - Number(/^[a-z]/i.test(b)))
}

const weakSignals = new Set(['Excel', '英语', '日语', 'ERP', 'SaaS', '项目管理'])
const transferable = new Set([...weakSignals, 'SQL', 'Python', '自动化', '人工智能', 'CRM', 'PMP'])
export function recommendationProfile(text: string, focus?: RecommendationFocus) {
  const normalized = text.normalize('NFKC').replace(/https?:\/\/\S+|[\w.+-]+@[\w.-]+/gi, '')
  const goal = normalized.match(/(?:求职意向|目标岗位|期望职位|意向岗位|应聘岗位|目标职位)[：: \t]*([^\r\n。]{1,60})/)?.[1] ?? ''
  const intent = terms(goal)
  // Long-tail titles stay request-local. They never appear in SQL, logs or output.
  const titles = goal.toLowerCase().split(/[，,、|；;\/]/).map(title => title.trim()).filter(title => /^[\p{L} ]{3,32}$/u.test(title))
  const skills = resumeSkills(normalized)
  const weighted = new Map(skills.map((skill, i) => [skill, intent.has(skill) ? 3 : weakSignals.has(skill) ? 0.4 : i < 6 ? 1.5 : 1]))
  const directions = Object.entries(fields).map(([name, field]) => ({
    name: name as RecommendationFocus, explicit: field.some(term => intent.has(term)),
    weight: field.reduce((total, term) => total + (weighted.get(term) ?? 0), 0),
  })).filter(item => item.weight).sort((a,b) => Number(b.explicit) - Number(a.explicit) || b.weight - a.weight)
  const explicit = directions.filter(item => item.explicit)
  const preferred = focus ? [focus] : (explicit.length ? explicit : directions).slice(0, 2).map(item => item.name)
  const related = new Set(preferred.flatMap(name => fields[name]))
  const directed = !!focus || explicit.length > 0
  // Keep stated overall tenure, but don't carry a previous occupation's years
  // into an unrelated career target.
  const experience = experienceYears(directed ? normalized.split(/[。；;，,\n]/).filter(line => {
    if (!/年|years?/i.test(line)) return false
    if (/(?:工作年限|从业年限|总经验)\s*[:为]?/.test(line)) return true
    const roles = [...terms(line).keys()].filter(term => !transferable.has(term))
    return !roles.length || roles.some(term => related.has(term))
  }).join('\n') : normalized, 'resume')
  return { weighted, preferred, related, intent, titles, focus, experience, directed }
}
export type RecommendationProfile = ReturnType<typeof recommendationProfile>

// Fixed expressions bound as query parameters, never interpolated into the SQL.
export function recallPatterns(profile: RecommendationProfile) {
  function expression(values: Iterable<string>) {
    const names = [...values].flatMap(variants)
    const english = names.filter(name => /^[a-z]/i.test(name)).map(escapeTerm)
    const parts = names.filter(name => !/^[a-z]/i.test(name)).map(escapeTerm)
    if (english.length) parts.push('(^|[^a-z0-9_])(' + english.join('|') + ')([^a-z0-9_]|$)')
    return parts.join('|') || '(?!)'
  }
  return [expression(profile.intent.size && !profile.focus ? profile.intent.keys() : profile.weighted.keys()), expression(profile.related)]
}

type Job = Pick<Opportunity, 'title'|'category'|'experience'|'postedAt'|'sourceUpdatedAt'|'availability'|'bookmark'>
export function explainMatch(profile: RecommendationProfile, job: Job, requirements: string, description: string, now: number): Recommendation | undefined {
  const heading = terms(job.title), required = terms(requirements)
  const body = terms(description)
  const all = new Set([...heading.keys(), ...required.keys(), ...body.keys()])
  const matches = [...all].filter(term => profile.weighted.has(term))
  const role = [...heading.keys(), ...terms(job.category).keys()].find(term => profile.related.has(term))
  const target = !profile.focus && [...heading.keys()].find(term => profile.intent.has(term))
  const titleMatch = !profile.focus && profile.titles.some(title => job.title.normalize('NFKC').toLowerCase().includes(title))
  if (profile.directed && !target && !titleMatch && ![...heading.keys()].some(term => profile.related.has(term))) {
    // A shared tool or an incidental mention in a JD cannot override a
    // conflicting job title when the user has selected a direction.
    if ([...heading.keys()].some(term => !transferable.has(term))) return
    if (!role && !matches.some(term => profile.related.has(term) && !transferable.has(term))) return
  }
  if (!role && !titleMatch && !matches.some(term => !weakSignals.has(term))) return
  // Weighted cosine accounts for narrow specialist JDs and broad keyword lists differently.
  let dot = 0, normJob = 0, normResume = 0
  for (const weight of profile.weighted.values()) normResume += weight ** 2
  for (const term of all) {
    const weight = heading.has(term) ? 3 : required.has(term) ? 2 : 1
    normJob += weight ** 2
    dot += weight * (profile.weighted.get(term) ?? 0)
  }
  const similarity = dot / (Math.sqrt(normJob * normResume) || 1)
  const reasons: string[] = [], checks: string[] = []
  let points = 60 * similarity + Math.min(12, 3 * matches.filter(skill => required.has(skill)).length)
  if (titleMatch) { points += 33; reasons.push('岗位名称包含求职意向') }
  else if (target) { points += 22; reasons.push('符合求职意向「' + target + '」') }
  else if (role) { points += profile.focus ? 35 : 10; reasons.push('方向相关「' + role + '」') }
  if (matches.length) reasons.push('共同技能或领域 · ' + matches.slice(0, 6).join('、'))
  if (profile.focus && !role) points *= 0.45
  const gaps = [...required.keys()].filter(term => !profile.weighted.has(term)).slice(0, 4)
  if (gaps.length) checks.push('要求中提到，简历未识别 · ' + gaps.join('、'))
  const years = job.experience.trim() ? experienceYears(job.experience, 'field') : experienceYears(requirements, 'requirement')
  if (years && profile.experience) {
    const check = compareYears(years, profile.experience)
    if (check === 'below') { points -= 18; checks.push('岗位经验起点 ' + years.min + ' 年，简历识别到 ' + profile.experience.min + ' 年') }
    else if (check === 'above') checks.push('简历标注年限超过岗位列出的 ' + years.max + ' 年，请核对经验范围')
    else if (check === 'within' && years.min !== undefined) { points += 5; reasons.push('达到标注的经验起点') }
  }
  const recent = Math.max(Date.parse(job.postedAt ?? '') || 0, Date.parse(job.sourceUpdatedAt ?? '') || 0)
  if (recent && recent <= now && now - recent <= 14 * 86400000) { points += 5; reasons.push('近 14 天发布或更新') }
  if (job.availability !== 'active') checks.push('投递前请到原站确认岗位状态')
  if (job.bookmark?.state === 'ready') points -= 5
  return { points: Math.max(0, Math.min(100, Math.round(points))), matches, reasons, checks }
}
