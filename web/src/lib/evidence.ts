import type { Experience } from '../../../shared/workspace'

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
export function evidenceRows(jd: string, resume: string, items: Experience[]) {
  const requirements = [...new Set(jd.split(/[\n。；;]/).map(t => t.trim()).filter(t => t.length >= 3 && !stop.has(t) &&
    !/^(https?:|来源|原站|公司[：:]|岗位[：:]|发布于|工作地点[：:]|职位名称[：:])/.test(t)))]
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
