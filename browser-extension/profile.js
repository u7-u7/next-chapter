// Only explicit labels are accepted. Ambiguous repetitions are dropped instead of choosing a value.
export const fields = [
  ['姓名', ['真实姓名', '本人姓名', '应聘人姓名', 'full name', 'name'], ['text']],
  ['姓氏', ['姓', 'last name', 'family name', 'surname'], ['text']],
  ['名字', ['名', 'first name', 'given name'], ['text']],
  ['手机', ['手机号', '手机号码', '联系电话', '电话', 'phone', 'phone number', 'mobile', 'mobile phone', 'mobile number', '常用手机', '联系手机'], ['tel', 'text']],
  ['邮箱', ['电子邮箱', '邮箱地址', '电子邮件', 'email', 'e-mail', 'email address', '常用邮箱', '联系邮箱', '电子邮箱地址'], ['email', 'text']],
  ['学校', ['毕业院校', '院校', '就读院校', '学校名称', 'university', 'school'], ['text']],
  ['专业', ['所学专业', '专业名称', 'major', 'field of study'], ['text']],
  ['学历', ['最高学历', 'degree', 'education level'], ['text', 'select-one']],
  ['所在城市', ['城市', '现居城市', '当前城市', 'city', 'current city'], ['text', 'select-one']],
  ['应聘职位', ['应聘岗位', '申请职位', '申请岗位', 'position applied for'], ['text', 'select-one']],
  ['毕业时间', ['毕业日期', 'graduation date'], ['text', 'month', 'date']],
  ['工作年限', ['工作年数', 'years of experience'], ['number', 'text']],
  ['最近公司', ['最近任职公司', '现任公司', '当前公司', 'current employer', 'current company', '目前公司'], ['text']],
  ['个人网站', ['个人主页', '作品集链接', 'portfolio url', 'website'], ['url', 'text']],
  ['GitHub 主页', ['github', 'github url', 'github 主页', 'github profile'], ['url', 'text']],
  ['LinkedIn 主页', ['linkedin', 'linkedin url', 'linkedin 主页', 'linkedin profile'], ['url', 'text']],
  ['自我介绍', ['个人简介', '自我评价', 'personal statement', 'summary'], ['textarea']],
]

function accepted(key, value) {
  if (!value || value.length > (key === '自我介绍' ? 500 : 100)) return false
  if (/[<>\p{Cc}\p{Cf}]|身份证|证件号|护照|银行卡|密码|验证码|口令|密钥|token|password|secret|\d{15,}/iu.test(value)) return false
  if (key === '手机') return /^\+?[\d ()-]+$/.test(value) && /^\d{7,14}$/.test(value.replace(/\D/g, ''))
  if (key === '邮箱') return /^[\w.+-]+@[\w.-]+\.[a-z]{2,}$/i.test(value)
  if (key === '工作年限') return /^\d{1,2}(\.5)?$/.test(value)
  if (key === '毕业时间') return /^\d{4}-(?:0[1-9]|1[0-2])(?:-(?:0[1-9]|[12]\d|3[01]))?$/.test(value)
  if (key === '姓氏' || key === '名字') return /^\p{L}[\p{L}\p{M}·.' -]{0,49}$/u.test(value)
  if (key === '姓名') return /^[\p{L}·.' -]{2,50}$/u.test(value)
  if (['个人网站', 'GitHub 主页', 'LinkedIn 主页'].includes(key)) {
    try {
      const url = new URL(value)
      if (url.protocol !== 'https:' || url.username || url.password || url.search || url.hash || url.port) return false
      if (key === 'GitHub 主页') return /^(www\.)?github\.com$/.test(url.hostname) && /^\/[a-z0-9-]+\/?$/i.test(url.pathname)
      if (key === 'LinkedIn 主页') return /^(www\.)?linkedin\.com$/.test(url.hostname) && /^\/in\/[^/]+\/?$/.test(url.pathname)
      return true
    } catch { return false }
  }
  return !/https?:\/\/|@|\d{7,}/iu.test(value)
}

export function fieldValue(profile, { key, type }) {
  const value = profile.get(key)
  if (key !== '毕业时间' || !value) return value
  if (type === 'month') return value.slice(0, 7)
  if (type === 'date' && value.length !== 10) return
  return value
}

export function parseProfile(text) {
  const values = new Map(), conflicts = new Set()
  for (const line of text.split(/\r\n?|\n/)) {
    const match = /^\s*([^:：]{1,32})[:：](.*)$/u.exec(line)
    if (!match) continue
    const label = match[1].trim().toLowerCase(), value = match[2].trim()
    const key = fields.find(([name, aliases]) => name.toLowerCase() === label || aliases.includes(label))?.[0]
    if (!key || !accepted(key, value)) continue
    if (values.has(key) && values.get(key) !== value) conflicts.add(key)
    values.set(key, value)
  }
  for (const key of conflicts) values.delete(key)
  return values
}
