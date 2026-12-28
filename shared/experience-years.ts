// Only compare durations stated as experience. Never infer tenure from age,
// education, calendar years, or overlapping employment dates.
export interface ExperienceYears { min?: number; max?: number }

const digits = '零一二三四五六七八九'
const amount = '(?:[0-9]{1,2}(?:\\.[0-9])?|[一二两三四五六七八九]?十[一二三四五六七八九]?|[零一二两三四五六七八九半])'
const ceilingAfterMinimum = new RegExp('^(?:及?以上|起)[,、\\s]*(' + amount + ')\\s*年(?:及?以下|以内)')
const duration = new RegExp(
  '(?<![0-9.零一二两三四五六七八九十百])(' + amount + ')' +
  '(?:\\s*年?\\s*[-~–—至到]\\s*(' + amount + '))?\\s*(\\+)?\\s*(?:年(半)?|years?\\b)', 'gi',
)
function numberOfYears(raw: string) {
  if (raw === '半') return 0.5
  if (/^[0-9]/.test(raw)) return Number(raw)
  const [tens, units] = raw.replace('两', '二').split('十')
  return units === undefined ? digits.indexOf(tens) : (tens ? digits.indexOf(tens) : 1) * 10 + digits.indexOf(units)
}

export function experienceYears(text: string, context: 'resume' | 'requirement' | 'field'): ExperienceYears | undefined {
  if (!/年|years?/i.test(text)) return
  const normalized = text.normalize('NFKC')
  if (context === 'field' && /不限|无要求|无需|不要求|不限制/.test(normalized)) return
  let firstMention: ExperienceYears | undefined
  for (const match of normalized.matchAll(duration)) {
    const before = normalized.slice(Math.max(0, match.index - 22), match.index).trimEnd()
    const after = normalized.slice(match.index + match[0].length, match.index + match[0].length + 32).trimStart()
    if (/(?:近|未来|毕业|在校|学制|合同期|保修期|每隔|不到|不满|不足|未满|没有|超过|大于|小于|少于|[<>])$/.test(before) && !/不(?:超过|少于)$/.test(before)) continue
    if (/^(?:级|制|度|前|后|在校|学习|就读|合同|内|[0-9一二两三四五六七八九十]+个?月)/.test(after)) continue
    if (context === 'resume' && /(?:职位要求|岗位要求|任职要求|申请要求|招聘条件|任职资格)[^。；\n]*$/.test(before)) continue
    const labeled = /(?:工作年限|从业年限|经验(?:年限|要求|基础)?|从业|工作)\s*[:为]?\s*(?:至少|最低|不少于|不低于|不超过|最多|[≥≤])?$/.test(before)
    const ceiling = after.match(ceilingAfterMinimum)
    const subject = ceiling ? after.slice(ceiling[0].length) : after
    const qualified = /^(?:及以上|以上|及以下|以下|以内|多|\+)?\s*[\p{L}+#. 、/-]{0,24}(?:经验|经历|experience\b)/iu.test(subject)
    if (!labeled && !qualified && !(context === 'field' && /^(?:至少|最低|不少于|不低于|不超过|最多|[≥≤])?$/.test(before))) continue
    const first = numberOfYears(match[1]) + (match[4] && !match[2] ? 0.5 : 0)
    const last = match[2] ? numberOfYears(match[2]) + (match[4] ? 0.5 : 0) : undefined
    if (last !== undefined && last < first) continue
    if (ceiling) {
      const max = numberOfYears(ceiling[1])
      return context !== 'resume' && max >= first ? { min: first, max } : undefined
    }
    const upper = /(?:不超过|最多|≤)$/.test(before) || /^(?:及以下|以下|以内)/.test(after)
    if (context === 'resume') {
      if (upper || last !== undefined) continue
      const atLeast = match[3] || /(?:至少|最低|不少于|不低于|≥)$/.test(before) || /^(?:及以上|以上|多|\+)/.test(after)
      const stated = { min: first, max: atLeast ? undefined : first }
      if (/(?:工作年限|从业年限|工作经验|总经验)\s*[:为]?$/.test(before) || /^工作经验/.test(after)) return stated
      firstMention ??= stated
      continue
    }
    if (upper) return { max: last ?? first }
    return { min: first, max: last }
  }
  return firstMention
}

export function compareYears(required: ExperienceYears, stated: ExperienceYears) {
  if (required.min !== undefined && stated.max !== undefined && stated.max < required.min) return 'below'
  if (required.max !== undefined && stated.min !== undefined && stated.min > required.max) return 'above'
  if ((required.min === undefined || (stated.min !== undefined && stated.min >= required.min)) &&
      (required.max === undefined || (stated.max !== undefined && stated.max <= required.max))) return 'within'
  return 'uncertain'
}
