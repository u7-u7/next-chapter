// Chrome copies this function into the isolated world of the current top-level document.
// Never pass the résumé to preview. The second invocation gets only individually approved values.
export function currentForm({ origin, fields, token, selected, site = '', notify = false }) {
  if (window !== window.top || location.protocol !== 'https:' || location.origin !== origin) return null
  const applying = Array.isArray(selected)
  const stateKey = Symbol.for('next-chapter:preview')
  const previous = globalThis[stateKey]
  delete globalThis[stateKey]
  if (applying && (previous?.token !== token || previous.url !== location.href || previous.site !== site || previous.expires < Date.now())) return null

  const recruitment = /求职|招聘|网申|应聘|申请职位|职位申请|申请岗位|岗位申请|简历投递|投递简历|申请工作|career[s]?\b|job (application|opening)|apply (now|for)/iu
  const account = /登录|登陆|注册|找回|改密|重置|认证|验证码|密码|账号|账户|支付|login|log[ -]?in|sign[ -]?(in|up)|register|authenticat|password|checkout|payment|captcha|one.time.code|\botp\b/iu
  const privateField = /密[钥码]|口令|证件|身份证|护照|签证|国籍|户籍|籍贯|民族|婚|性别|生日|出生|政治|健康|病史|残疾|年龄|住址|(?<!邮箱)地址|银行卡|社保|税号|薪资|收入|紧急|推荐人|联系人|担保人|亲属|家属|验证|安全问题|username|user[_ -]?id|account|code|token|pin\b|secret|passw|otp|identity|id[_ -]?(card|no|number)|passport|ssn|citizen|nationality|gender|birth|bank|credit|card|salary|(?<!email )address|emergency|reference|referr|guardian/iu
  const title = document.title
  if (account.test(title) || account.test(location.pathname)) return null
  const clean = text => text.trim().toLowerCase().replace(/[＊*✱:：]/gu, '').replace(/[（(](必填|选填|required|optional)[）)]/giu, '').trim()
  const find = label => fields.find(([key, aliases]) => key.toLowerCase() === label || aliases.includes(label))

  function visible(el) {
    if (el.closest('[hidden],[inert],[aria-hidden="true"],[aria-disabled="true"],[aria-readonly="true"]')) return false
    const box = el.getBoundingClientRect()
    const x = box.left + box.width / 2, y = box.top + box.height / 2
    if (box.width < 24 || box.height < 12 || document.elementFromPoint(x, y) !== el) return false
    for (let node = el; node; node = node.parentElement) {
      const style = getComputedStyle(node)
      if (style.visibility !== 'visible' || Number(style.opacity) < .8 || style.clipPath !== 'none') return false
    }
    return true
  }

  // Some Chinese application editors group fields in a section without a native form.
  // Only accept those groups on a known host, with both a job context and an explicit label.
  const domestic = site === 'feishu' || site === 'beisen'
  function container(el) {
    if (el.form) return el.form
    if (!domestic || el.hasAttribute('form') || !/简历|应聘|网申|投递|apply|resume/iu.test(title + ' ' + location.pathname)) return
    return el.closest('[role="form"],.ud-formily-form,section,main')
  }

  function validForm(form) {
    const action = new URL(form.action || location.href, location.href)
    if (action.origin !== origin || action.protocol !== 'https:' || action.username || action.password) return false
    const heading = form.querySelector('legend,h1,h2,h3')?.innerText || ''
    const identity = [heading, form.id, form.getAttribute('name'), form.getAttribute('aria-label'), action.pathname].join(' ')
    const hosted = (site === 'greenhouse' || site === 'lever') && form.id === 'application-form'
    if (!(hosted || recruitment.test(title + ' ' + identity) || (domestic && /简历|投递|apply|resume/iu.test(title + ' ' + identity))) || account.test(identity) || /订阅|客服|反馈|留言|newsletter|subscribe|contact.us/iu.test(identity)) return false
    const controls = form.elements || form.querySelectorAll('input,textarea,select')
    return !Array.from(controls).some(item => {
      // Lever includes non-editable provider controls. Never touch them or any challenge.
      if (hosted && site === 'lever' && ((item.type === 'hidden' && item.name === 'h-captcha-response') ||
          (item.type === 'submit' && item.id === 'hcaptchaSubmitBtn'))) return false
      return item.type === 'password' ||
        account.test([item.autocomplete, item.name, item.id, item.placeholder, item.getAttribute('aria-label')].join(' '))
    })
  }

  function siteLabel(el) {
    if (site === 'feishu') {
      const row = el.closest('.ud-formily-item')
      if (!row || row.querySelectorAll('input:not([type="hidden"]),textarea,select').length !== 1) return
      return [row.querySelector('.ud-formily-item-label')?.innerText, row.dataset.formFieldI18nName, el.dataset.formFieldI18nName].filter(Boolean)
    }
    if (site === 'beisen') {
      for (const row of [el.parentElement, el.parentElement?.parentElement]) {
        if (!row || row.querySelectorAll('input:not([type="hidden"]),textarea,select').length !== 1) continue
        const labels = row.querySelectorAll(':scope > label')
        if (labels.length === 1 && !labels[0].htmlFor) return [labels[0].innerText]
      }
    }
  }

  function candidate(el) {
    if (el.matches(':disabled,[readonly],[is],[role="combobox"],[aria-autocomplete],[list]') || el.tabIndex < 0 ||
        !['text','tel','email','url','month','date','number','select-one','textarea'].includes(el.type) ||
        el.value !== '' || el.validity.badInput || !visible(el)) return
    if (el.type === 'select-one' && el.selectedIndex >= 0 && !/^(?:[-— ]*|请选择.*|select.*|choose.*)$/iu.test(el.selectedOptions[0].label.trim())) return
    const labels = Array.from(el.labels || [], label => label.innerText)
    const aria = el.getAttribute('aria-label')
    if (aria) labels.push(aria)
    const refs = el.getAttribute('aria-labelledby')
    if (refs) labels.push(refs.split(/\s+/).map(id => document.getElementById(id)?.innerText || '').join(' '))
    const extra = siteLabel(el)?.filter(value => value.trim()) || []
    if (!el.form && !extra.length) return
    const names = [...labels.filter(value => value.trim()), ...extra]
    const label = names[0] || el.placeholder || ''
    if (label.length > 64 || /[\p{Cf}]/u.test(label)) return
    const field = find(clean(label))
    if (!field || !field[2].includes(el.type) || names.some(item => find(clean(item)) !== field)) return
    // Reject contradictions between native field identifiers and the visible label.
    const known = site === 'greenhouse'
      ? { first_name: '名字', last_name: '姓氏', phone: '手机', email: '邮箱' }
      : site === 'lever'
        ? { name: '姓名', phone: '手机', email: '邮箱', org: '最近公司', 'urls[GitHub]': 'GitHub 主页', 'urls[LinkedIn]': 'LinkedIn 主页' }
        : {}
    if ([el.name, el.id].some(id => Object.hasOwn(known, id) && known[id] !== field[0])) return
    const hints = [el.id, el.name, el.title, el.placeholder, el.closest('fieldset')?.querySelector('legend')?.innerText, ...labels].join(' ')
    if (account.test(hints) || privateField.test(hints) || /验证码|口令|登录|密码|证件|推荐人|紧急联系人/iu.test((el.parentElement === el.form ? '' : el.parentElement?.innerText?.slice(0, 80)) || '')) return
    const expected = { 姓名: 'name', 姓氏: 'family-name', 名字: 'given-name', 手机: 'tel', 邮箱: 'email', 所在城市: 'address-level2', 最近公司: 'organization', 个人网站: 'url' }
    if (!['', 'on', 'off', expected[field[0]]].includes(el.getAttribute('autocomplete') || '')) return
    return { key: field[0], label: label.trim(), type: el.type }
  }

  const forms = new Map(), nodes = new WeakMap(), rows = []
  const approved = applying ? new Map(selected.map(item => [item.id, item.value])) : null
  let count = 0
  for (const el of document.querySelectorAll('input,textarea,select')) {
    const prior = applying && previous.nodes.get(el)
    if (applying && (!prior || !approved.has(prior.id))) continue
    const form = container(el)
    if (!form) continue
    const item = candidate(el)
    if (!item) continue
    if (applying && location.href !== previous.url) break
    if (applying || !forms.has(form)) forms.set(form, validForm(form))
    if (!forms.get(form)) continue
    if (!applying) {
      const id = crypto.randomUUID()
      nodes.set(el, { ...item, id, form, name: el.name, domId: el.id, action: form.action })
      rows.push({ ...item, id })
      continue
    }
    if (prior.form !== form || prior.name !== el.name || prior.domId !== el.id || prior.action !== form.action || prior.label !== item.label || prior.key !== item.key || prior.type !== item.type) continue
    const value = approved.get(prior.id)
    if (!value || (el.maxLength >= 0 && value.length > el.maxLength) || (el.minLength > 0 && value.length < el.minLength)) continue
    if ((el.type === 'date' && value.length !== 10) || (el.type === 'month' && value.length !== 7)) continue
    if (el.type === 'select-one') {
      const option = Array.from(el.options).find(opt => opt.label.trim() === value && !opt.matches(':disabled') && !opt.hidden && opt.value)
      if (!option) continue
      el.selectedIndex = option.index
      if (notify && site) {
        el.dispatchEvent(new Event('change', { bubbles: true }))
        if (!el.isConnected || el.selectedIndex !== option.index) continue
      }
    } else {
      // Keep native validation and never click, press Enter or submit.
      el.value = value
      if (el.value !== value || !el.validity.valid) { el.value = ''; continue }
    }
    if (notify && site && el.type !== 'select-one') {
      el.dispatchEvent(new Event('input', { bubbles: true }))
      if (!el.isConnected || el.value !== value) continue
    }
    count++
  }
  if (applying) return { count }
  // Bind confirmation to the same DOM nodes without storing any pasted values on the page.
  globalThis[stateKey] = { nodes, token, site, url: location.href, expires: Date.now() + 120000 }
  setTimeout(() => { if (globalThis[stateKey]?.token === token) delete globalThis[stateKey] }, 120000)
  return { rows }
}
