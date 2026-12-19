import { fields, fieldValue, parseProfile } from './profile.js'
import { siteFor } from './sites.js'
import { currentForm } from './form.js'

const element = id => document.getElementById(id)
const data = element('data'), trust = element('trust'), status = element('status')
const preview = element('preview'), fill = element('fill'), rows = element('rows')
let page, pending, expiration, generation = 0

function show(message) {
  status.textContent = message
  if (message) status.focus()
}
function update() {
  preview.disabled = !page || !trust.checked || !data.value.trim() || !!pending
  const selected = rows.querySelectorAll('input:checked').length
  fill.disabled = !pending || selected === 0
  fill.textContent = selected ? '确认填写 ' + selected + ' 项' : '确认填写'
}
function reset(message = '', keep = false) {
  generation++
  clearTimeout(expiration)
  pending = undefined
  if (!keep) data.value = ''
  trust.checked = false
  element('notify').checked = false
  rows.replaceChildren()
  element('review').hidden = true
  element('source').hidden = false
  update()
  show(message)
}
function armExpiry() {
  clearTimeout(expiration)
  expiration = setTimeout(() => reset('已清除过期资料，请重新粘贴。'), 120000)
}
async function start() {
  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true })
    const url = new URL(tab.url)
    if (url.protocol !== 'https:' || url.username || url.password || !tab.id) throw new Error()
    page = { tabId: tab.id, url: tab.url, origin: url.origin, site: siteFor(tab.url) }
    element('site').textContent = page.origin + (page.site ? ' · ' + page.site.name : '')
    data.disabled = false
    trust.disabled = false
    data.focus()
  } catch {
    element('site').textContent = '不可用'
    show('请在可信的 HTTPS 招聘页面点击扩展图标。')
  }
}
async function run(request, args, documentId) {
  const { tabId, origin, url } = page
  const tab = await chrome.tabs.get(tabId)
  if (generation !== request || !tab.active || tab.url !== url || tab.pendingUrl) throw new Error()
  const target = documentId ? { tabId, documentIds: [documentId] } : { tabId, frameIds: [0] }
  const [frame] = await chrome.scripting.executeScript({
    target, world: 'ISOLATED', func: currentForm, args: [{ ...args, fields, origin, site: page.site?.id || '' }],
  })
  if (frame?.frameId !== 0 || !frame.documentId || !frame.result) throw new Error()
  return frame
}

preview.addEventListener('click', async () => {
  if (!page || !trust.checked || preview.disabled) return
  const profile = parseProfile(data.value)
  if (!profile.size) { show('未找到普通求职字段。请用“姓名：林晓”这样的格式，每行一项。'); return }
  const token = crypto.randomUUID(), request = ++generation
  preview.disabled = true
  show('')
  try {
    const { documentId, result } = await run(request, { token })
    if (request !== generation) return
    const choices = []
    for (const item of result.rows) {
      const value = fieldValue(profile, item)
      if (!value) continue
      const label = document.createElement('label'), input = document.createElement('input')
      const text = document.createElement('span'), heading = document.createElement('strong')
      label.className = 'check'
      input.type = 'checkbox'
      heading.textContent = item.label + ' · ' + item.type
      text.append(heading, value)
      label.append(input, text)
      rows.append(label)
      choices.push({ input, id: item.id, value })
    }
    if (!choices.length) {
      show('没有匹配到可见且为空的普通字段。请检查字段标签、表单类型或页面位置。')
      return
    }
    element('reactive').hidden = !page.site
    pending = { token, documentId, choices }
    element('source').hidden = true
    element('review').hidden = false
    choices[0].input.focus()
    armExpiry()
  } catch {
    if (request === generation) show('未确认当前招聘表单，或页面已变化。请检查网站后重新打开助手。')
  } finally { if (request === generation) update() }
})

fill.addEventListener('click', async () => {
  if (!pending || fill.disabled) return
  const { token, documentId, choices } = pending
  const selected = choices.filter(row => row.input.checked).map(({ id, value }) => ({ id, value }))
  if (!selected.length) return
  const notify = !!page.site && element('notify').checked
  reset()
  const request = generation
  data.disabled = true; trust.disabled = true
  show('正在核对已选字段…')
  try {
    const { result } = await run(request, { token, selected, notify }, documentId)
    if (request === generation) show(`已填写 ${result.count} 项，跳过 ${selected.length - result.count} 项。请回到网页检查，助手未提交。`)
  } catch {
    if (request === generation) show('页面已变化或预览已过期。请检查网页后重新预览。')
  } finally { data.disabled = false; trust.disabled = false }
})

data.addEventListener('input', () => { generation++; trust.checked = false; armExpiry(); update() })
trust.addEventListener('change', () => { generation++; update() })
rows.addEventListener('change', update)
element('back').addEventListener('click', () => { reset('', true); armExpiry(); data.focus() })
element('clear').addEventListener('click', () => reset('已清除助手中的资料。'))
window.addEventListener('pagehide', () => { reset(); page = undefined })
void start()
