import { deriveKey, encrypt, decrypt, vault } from './vault.js'

const el = id => document.getElementById(id)
const editor = el('editor'), records = el('records'), status = el('status')
const inputs = [...editor.querySelectorAll('input,textarea')]
let envelope, key, library, current, modified = false, generation = 0

async function run(action) {
  const start = generation
  el('controls').disabled = true
  status.textContent = '正在处理…'
  try {
    const message = await action(() => start === generation)
    if (start === generation) status.textContent = message
  } catch (error) {
    if (start !== generation) return
    status.textContent = error instanceof TypeError ? '连接失败，请联网后重试。已保存的本机修改仍保留。'
      : error instanceof DOMException ? '浏览器未能读写离线副本，请检查存储空间和网站权限。' : error.message
  } finally {
    if (start === generation) el('controls').disabled = false
  }
}

function lock() {
  generation++
  key = library = current = undefined
  modified = false
  records.replaceChildren()
  editor.reset()
  el('access').reset()
  el('workspace').hidden = el('lock').hidden = true
  el('controls').disabled = true
  el('access').hidden = true
  status.textContent = '已锁定。'
}

async function init() {
  if (!window.isSecureContext || !crypto.subtle || !navigator.serviceWorker || !window.indexedDB) {
    status.textContent = '需要支持本机加密和离线存储的浏览器。请使用 HTTPS 或本机回环地址。'
    return
  }
  const start = generation
  const stored = await vault()
  if (start !== generation) return
  envelope = stored
  el('intro').textContent = envelope ? '输入离线口令打开本机副本。'
    : '启用后会将当前登录账号的全部经历加密保存到此浏览器。此浏览器仅保存一个账号的副本。'
  el('unlock').textContent = envelope ? '解锁' : '启用并下载经历'
  el('repeat').hidden = !!envelope
  el('clear').hidden = !envelope
  el('access').hidden = el('controls').disabled = false
  status.textContent = ''
}

async function save(next, secretKey = key, salt = envelope.salt) {
  const start = generation
  const encrypted = await encrypt(secretKey, salt, next)
  if (start !== generation) return
  await vault({ expected: envelope?.token, next: encrypted })
  if (start !== generation) return
  key = secretKey
  envelope = encrypted
  library = next
}

async function request(path, scope, body) {
  const response = await fetch(path, {
    method: body ? 'PUT' : 'GET', cache: 'no-store', redirect: 'error', signal: AbortSignal.timeout(15000),
    headers: { ...(scope && { 'X-User-Scope': scope }), ...(body && { 'Content-Type': 'application/json' }) },
    body: body && JSON.stringify(body),
  })
  if (!response.ok) {
    const result = await response.json().catch(() => null)
    if (response.status === 401 || result?.error?.code === 'scope_changed') throw new Error('请在在线素材库登录原账号，再试一次。')
    if (response.status === 409) throw new Error('线上经历已修改或删除。本机稿仍保留，请核对后另存为新经历。')
    throw new Error('请求失败，请检查连接或填写内容后重试。')
  }
  return response.json()
}

async function install() {
  const worker = await navigator.serviceWorker.register('./worker.js')
  if (worker.active) return
  await Promise.race([navigator.serviceWorker.ready, new Promise((_, reject) => {
    setTimeout(() => reject(new Error('离线页面准备失败，请联网后重试。')), 15000)
  })])
}

el('access').onsubmit = event => {
  event.preventDefault()
  const secret = el('secret').value
  if (!envelope && (secret.trim().length < 12 || secret !== el('confirmation').value)) {
    status.textContent = '请重复输入相同的口令，去掉首尾空格后至少 12 个字符。'
    return
  }
  el('access').reset()
  run(async active => {
    const salt = envelope?.salt || crypto.getRandomValues(new Uint8Array(16))
    const secretKey = await deriveKey(secret, salt)
    if (!active()) return
    if (envelope) {
      let contents
      try { contents = await decrypt(secretKey, envelope) }
      catch { throw new Error('口令不匹配或本机副本已损坏。') }
      if (!active()) return
      library = contents
      key = secretKey
    } else {
      const { user } = await request('/api/auth/me')
      if (!active()) return
      if (!user) throw new Error('请先在在线素材库登录。')
      const scope = user.tenantId + ':' + user.id
      const { items } = await request('/api/experiences', scope)
      if (!active()) return
      await install()
      if (!active()) return
      await save({ scope, items, pending: [] }, secretKey, salt)
    }
    if (!active()) return
    el('access').hidden = true
    el('workspace').hidden = el('lock').hidden = el('clear').hidden = false
    render()
    return '已打开本机副本。离开设备前请锁定。'
  })
}

function select(item) {
  current = item
  modified = false
  records.value = item?.id || ''
  editor.hidden = !item
  for (const input of inputs) input.value = item?.[input.name] || ''
  el('copy').hidden = !item?.revision || !library.pending.includes(item.id)
}

function render(id) {
  const { items, pending } = library
  records.replaceChildren(...items.map(item => new Option((pending.includes(item.id) ? '待同步 · ' : '') + item.title, item.id)))
  el('sync').textContent = '同步修改（' + pending.length + '）'
  el('sync').disabled = !pending.length
  el('refresh').disabled = !!pending.length
  select(items.find(item => item.id === id) || items[0])
}

const canLeave = () => !modified || confirm('放弃未保存的输入？')
editor.oninput = () => { modified = true }
records.onchange = () => {
  if (canLeave()) select(library.items.find(item => item.id === records.value))
  else records.value = current.id
}
el('add').onclick = () => { if (canLeave()) select({ id: crypto.randomUUID(), revision: 0 }) }
editor.onsubmit = event => {
  event.preventDefault()
  const item = { ...current }
  for (const input of inputs) item[input.name] = input.value.trim()
  if (!item.title) { status.textContent = '请填写项目名称。'; return }
  run(async active => {
    await save({ ...library, items: [item, ...library.items.filter(row => row.id !== item.id)],
      pending: [...new Set([...library.pending, item.id])] })
    if (active()) render(item.id)
    return '已加密保存到本机。联网后点击「同步修改」。'
  })
}
el('copy').onclick = () => {
  if (modified) { status.textContent = '请先保存输入。'; return }
  if (!confirm('保留线上原记录，本机修改将在同步时新增为另一条经历。继续吗？')) return
  run(async active => {
    const item = { ...current, id: crypto.randomUUID(), revision: 0 }
    await save({ ...library, items: [item, ...library.items.filter(row => row.id !== current.id)],
      pending: library.pending.map(id => id === current.id ? item.id : id) })
    if (active()) render(item.id)
    return '已转为新经历。同步后可以刷新线上原记录。'
  })
}

el('refresh').onclick = () => {
  if (!canLeave()) return
  run(async active => {
    const { items } = await request('/api/experiences', library.scope)
    if (!active()) return
    await save({ ...library, items })
    if (active()) render(current?.id)
    return '已获取最新线上经历。'
  })
}
el('sync').onclick = () => {
  if (modified) { status.textContent = '请先保存输入。'; return }
  run(async active => {
    // Keep the original revision on every retry. A lost response must not cause an overwrite.
    const { items } = await request('/api/experiences', library.scope)
    if (!active()) return
    for (const id of library.pending) {
      const stored = await vault()
      if (!active()) return
      if (stored?.token !== envelope.token) throw new Error('本机副本已被另一页面修改或清除，请刷新后再同步。')
      const { id: itemId, ...body } = library.items.find(item => item.id === id)
      const remote = items.find(item => item.id === id)
      const same = remote && inputs.every(input => remote[input.name] === body[input.name])
      let saved
      try { saved = same ? remote : await request('/api/experiences/' + itemId, library.scope, body) }
      catch (error) { if (active()) render(id); throw error }
      if (!active()) return
      await save({ ...library, items: library.items.map(item => item.id === id ? saved : item),
        pending: library.pending.filter(key => key !== id) })
      if (!active()) return
      render(current?.id)
    }
    return '所有本机修改已同步。点击「从线上刷新」获取其他设备的更新。'
  })
}
el('clear').onclick = () => {
  if (!confirm('永久删除此浏览器中的所有离线经历，包括未同步的修改？线上资料将保留。')) return
  run(async active => {
    await vault({ expected: envelope.token })
    if (!active()) return
    lock()
    await init()
  })
}
el('lock').onclick = () => { if (canLeave()) { lock(); void init() } }
window.addEventListener('beforeunload', event => { if (modified) { event.preventDefault(); event.returnValue = true } })
window.addEventListener('pagehide', lock)
window.addEventListener('pageshow', event => { if (event.persisted) void init() })
if (window.BroadcastChannel) new BroadcastChannel('next-chapter-auth').onmessage = () => { lock(); void init() }
init().catch(() => { status.textContent = '无法访问离线副本，请检查浏览器存储权限。' })
