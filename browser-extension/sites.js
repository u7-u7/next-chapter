// Only a URL verified by the popup chooses an adapter. No host permissions are requested.
export function siteFor(address) {
  const { protocol, hostname, port, pathname } = new URL(address)
  if (protocol !== 'https:' || port) return null
  if (/^jobs(?:\.eu)?\.lever\.co$/.test(hostname) && /^\/[^/]+\/[^/]+\/apply\/?$/.test(pathname)) {
    return { id: 'lever', name: 'Lever' }
  }
  if (/^(?:job-boards(?:\.eu)?|boards)\.greenhouse\.io$/.test(hostname) && /^\/[^/]+\/jobs\/\d+\/?$/.test(pathname)) {
    return { id: 'greenhouse', name: 'Greenhouse' }
  }
  if (/^[a-z0-9-]+\.jobs\.feishu\.cn$/.test(hostname)) return { id: 'feishu', name: '飞书招聘' }
  if (/^[a-z0-9-]+\.zhiye\.com$/.test(hostname)) return { id: 'beisen', name: '北森' }
  return null
}
