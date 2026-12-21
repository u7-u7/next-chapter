import type { Experience } from '../../../shared/workspace.js'

export const fields = [
  ['title','项目名称'], ['background','背景与目标'], ['responsibility','我的职责'], ['challenge','遇到的困难'],
  ['action','我采取的行动'], ['outcome','可验证的成果'], ['skills','技术与能力标签'],
] as const

export function experienceText(item: Experience) {
  return fields.filter(([key]) => item[key]).map(([key,label]) => label + '　' + item[key]).join('\n')
}

// Literal evidence, never a suitability score. Keep excerpts verbatim for verification.
const stop = new Set(['以及','以上','相关','岗位','工作','要求','负责','经验','使用','能力','熟悉','熟练','具备','掌握','优先','我们','良好','进行','可以','能够','了解','描述','技能','任职','职责','开发','项目','任职要求','职位描述','岗位描述','岗位要求','参与','公司','以上学历'])
const tokens = (s: string) => (s.toLowerCase().match(/[a-z][a-z0-9.+#_-]*|[\u3400-\u9fff]+/g) ?? []).flatMap(t => {
  if (/^[a-z]/.test(t)) return [t.replace(/\.+$/,'')]
  return Array.from({length:t.length-1},(_,i)=>t.slice(i,i+2)).filter(w=>!stop.has(w))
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

export function evidenceRows(jd: string, resume: string, items: Experience[]) {
  const requirements = jobRequirements(jd)
  const fragments = (text:string, label:string) => text.split('\n').filter(t=>t.trim()).map(text=>({label,text, terms:new Set(tokens(text))}))
  const evidence = [...fragments(resume,'简历'), ...items.flatMap(item=>fragments(experienceText(item),item.title))]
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
    const terms = [...new Set(tokens(requirement))]
    const scores = new Map<number,number>()
    for (const term of terms) {
      for (const i of index.get(term) ?? []) scores.set(i,(scores.get(i) ?? 0)+1)
    }
    let winner = -1, highest = 0
    for (const [i,score] of scores) if (score>highest) { winner=i; highest=score }
    const fragment = evidence[winner]
    if (!fragment) return { requirement, best: undefined }
    const overlap: string[] = []
    for (const term of terms.filter(t => fragment.terms.has(t))) {
      const last = overlap.at(-1)
      const phrase = (last ?? '') + term.slice(1)
      if (last && /^[\u3400-\u9fff]{2}$/.test(term) && last.endsWith(term[0]) &&
          requirement.includes(phrase) && fragment.text.includes(phrase)) overlap[overlap.length-1]=phrase
      else overlap.push(term)
    }
    return { requirement, best: { label:fragment.label,text:fragment.text,overlap } }
  })
}
