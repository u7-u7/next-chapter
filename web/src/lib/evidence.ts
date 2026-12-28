import type { Experience } from '../../../shared/workspace.js'
import { compareYears, experienceYears, type ExperienceYears } from '../../../shared/experience-years.js'

export const fields = [
  ['title','项目名称'], ['background','背景与目标'], ['responsibility','我的职责'], ['challenge','遇到的困难'],
  ['action','我采取的行动'], ['outcome','可验证的成果'], ['skills','技术与能力标签'],
] as const

export function experienceText(item: Experience) {
  return fields.filter(([key]) => item[key]).map(([key,label]) => label + '　' + item[key]).join('\n')
}

// Literal evidence, never a suitability score. Keep excerpts verbatim for verification.
const stop = new Set([
  '以及','以上','相关','岗位','工作','要求','负责','经验','使用','能力','熟悉','熟练','具备','掌握','优先','我们','良好','进行','可以','能够','了解',
  '描述','技能','任职','职责','开发','项目','任职要求','职位描述','岗位描述','岗位要求','参与','公司','以上学历',
  '优化','提升','改进','协助','推动','落实','确保','承担','完成','开展','持续','独立','包括','至少','基本','主要',
])
const chinese = typeof Intl.Segmenter === 'function' ? new Intl.Segmenter('zh-CN', { granularity: 'word' }) : undefined
const singleStop = /^[的地得和与并或及等在为有对将了中用做可需是由到从以年个一二三四五六七八九十]$/
const tokens = (s: string) => (s.normalize('NFKC').match(/[a-z][a-z0-9.+#_-]*|[\u3400-\u9fff]+/gi) ?? []).flatMap(t => {
  if (/^[a-z]/i.test(t)) return [t.replace(/\.+$/,'')]
  const words = chinese ? Array.from(chinese.segment(t), word => word.segment) : [t]
  const terms: string[] = []
  for (let i = 0; i < words.length; i++) {
    let word = words[i]!
    if (stop.has(word) || singleStop.test(word) || /^[零一二两三四五六七八九十半]+年$/.test(word)) continue
    // ICU can tokenize 整机 as 整 + 机 and 自动化 as 自动 + 化. Keep the
    // whole term without turning a single character into independent evidence.
    const next = words[i + 1]
    if (next && !stop.has(next) && !singleStop.test(next) &&
        (word.length === 1 && (next.length === 1 || /^[微高低跨多]$/.test(word)) ||
         word.length > 1 && /^[化性员者师器库端型率线层人式]$/.test(next))) {
      word += next
      i++
    }
    if (word.length > 1 && !stop.has(word)) terms.push(word)
  }
  return terms
})

// Pasted or edited jobs can contain individual fields without the full catalog header.
// Match the whole label, not prefixes such as “来源分析”. Keep explicit 经验 and 学历 requirements.
const metadataFields = new Set([
  '原始岗位名称','原始公司名称','目录编号','公开目录版本','原始岗位链接','官方岗位列表入口','官方岗位列表入口（不代表单条岗位详情）',
  '来源','来源编号','来源状态','来源更新于','来源采集于','来源快照于','来源链接','原站','原站链接','发布于',
  '公司','公司名称','岗位','岗位名称','职位名称','国家','地点','工作地点','类别','招聘类型','工作类型','薪资',
])
const sectionHeading = /^(?:岗位描述|职位描述|岗位职责|工作职责|任职要求|岗位要求|任职资格|职位要求)\s*[：:]?$/

function jobRequirements(jd: string) {
  const lines = jd.trim().split(/\r\n?|\n/).map(line => line.trim())
  // importSnapshot writes provenance before the JD. Remove that block before
  // splitting sentences so punctuation inside a company name or URL cannot leak through.
  const start = lines.findIndex(line => /^岗位描述\s*[：:]?$/.test(line))
  const imported = start > 0 && /^原始岗位名称\s*[：:]/.test(lines[0]) &&
    lines.slice(0, start).some(line => /^目录编号\s*[：:]/.test(line))
  const body = imported ? lines.slice(start + 1) : lines
  const parts = body.flatMap(line => line.split(/[。；;]/)).map(part => part.trim())
  return [...new Set(parts.filter(part => {
    if (part.length < 3 || stop.has(part) || sectionHeading.test(part) || /^https?:\/\//i.test(part)) return false
    const separator = part.search(/[：:]/)
    return separator < 0 || !metadataFields.has(part.slice(0, separator).trim())
  }))]
}

function yearAdvice(required: ExperienceYears, stated?: ExperienceYears, verifyScope = false) {
  if (!stated) return '未找到明确的从业年限，请核实。'
  const years = (stated.max === undefined ? '至少 ' : '') + stated.min + ' 年'
  switch (compareYears(required, stated)) {
    case 'below': return `资料标注 ${years}，低于岗位要求的 ${required.min} 年。`
    case 'above': return `资料标注 ${years}，高于岗位列出的 ${required.max} 年，请核实。`
    case 'uncertain': return `资料标注 ${years}，请核对实际年限。`
    case 'within': return verifyScope ? `资料标注 ${years}，请单独核实该方向的年限。` : `年限相符（${years}），请核对经验方向。`
  }
}

export function evidenceRows(jd: string, resume: string, items: Experience[]) {
  const requirements = jobRequirements(jd)
  const fragments = (value: string, label: string) => value.split('\n').filter(t => t.trim()).map(text => ({
    label, text, terms: new Set(tokens(text).map(t => t.toLowerCase())), years: experienceYears(text, 'resume'),
  }))
  const evidence = [...fragments(resume, '简历'), ...items.flatMap(item => fields.flatMap(([key]) => fragments(item[key], item.title)))]
  const durations = evidence.filter(fragment => fragment.years)
  const overall = durations.find(fragment => /工作年限|从业年限|工作经验|总经验/.test(fragment.text)) ?? durations[0]
  // Build the index once, so a long job posting does not rescan every line per term.
  const index = new Map<string,number[]>()
  evidence.forEach((fragment,i) => {
    for (const term of fragment.terms) {
      const positions = index.get(term) ?? []
      positions.push(i)
      index.set(term,positions)
    }
  })
  return requirements.map(requirement => {
    const years = experienceYears(requirement, 'requirement')
    const terms = new Map(tokens(requirement).map(term => [term.toLowerCase(), term]))
    const scores = new Map<number,number>()
    for (const term of terms.keys()) {
      for (const i of index.get(term) ?? []) scores.set(i,(scores.get(i) ?? 0)+1)
    }
    let winner = -1, highest = 0
    for (const [i,score] of scores) {
      if (score > highest || (score === highest && years && evidence[i]?.years && !evidence[winner]?.years)) {
        winner = i
        highest = score
      }
    }
    // A role and the stated duration may be on different lines. Cite both;
    // do not add up overlapping periods or infer a skill's tenure from dates.
    const fragment = evidence[winner] ?? (years ? overall : undefined)
    const separate = years && !fragment?.years && overall ? { label: overall.label, text: overall.text } : undefined
    const scope = years && requirement.match(/年半?(?:及?以上|及?以下|以内|多|\+)?\s*([^，。；,;]{1,24}?)(?:经验|经历)/)?.[1]
    const checkScope = scope && tokens(scope).some(term => !fragment?.years || !fragment.terms.has(term.toLowerCase()))
    const advice = years ? yearAdvice(years, fragment?.years ?? overall?.years, !!checkScope) : undefined
    if (!fragment) return { requirement, best: undefined, advice }
    const overlap: string[] = []
    for (const [key,term] of terms) {
      if (!fragment.terms.has(key)) continue
      const last = overlap.at(-1)
      const phrase = (last ?? '') + term
      if (last && /^[\u3400-\u9fff]+$/.test(term) &&
          requirement.includes(phrase) && fragment.text.includes(phrase)) overlap[overlap.length-1]=phrase
      else overlap.push(term)
    }
    return { requirement, best: { label:fragment.label,text:fragment.text,overlap }, separate, advice }
  })
}
