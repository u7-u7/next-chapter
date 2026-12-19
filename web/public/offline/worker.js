// Only this isolated editor is available offline. API requests always go to the server.
// Bump this cache version whenever a shell asset changes.
const version = 'next-chapter-experiences-v2'
const assets = ['index.html', 'editor.js', 'vault.js'].map(name => new URL(name, self.registration.scope).href)
self.addEventListener('install', event => {
  event.waitUntil(caches.open(version).then(cache => cache.addAll(assets)))
})
self.addEventListener('activate', event => {
  event.waitUntil(caches.keys().then(keys => Promise.all(keys
    .filter(key => key.startsWith('next-chapter-experiences-') && key !== version)
    .map(key => caches.delete(key)))))
})
self.addEventListener('fetch', event => {
  const request = event.request
  const url = request.url === self.registration.scope ? assets[0] : request.url
  if (request.method !== 'GET' || !assets.includes(url)) return
  event.respondWith(caches.open(version).then(async cache => (await cache.match(url)) || fetch(request)))
})
