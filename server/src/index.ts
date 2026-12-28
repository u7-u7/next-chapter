import { initializeDatabase, recoverInterruptedTasks } from './db.js'
import { config } from './config.js'
import { createApp } from './app.js'
import staticFiles from '@fastify/static'
import { existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { startNotifications } from './notifications/push.js'
import { startCatalogSync } from './opportunities/schedule.js'
await initializeDatabase()
const app = await createApp()
const webRoot = fileURLToPath(new URL('../../dist/web/', import.meta.url))
if (existsSync(webRoot)) {
  await app.register(staticFiles, {
    root: webRoot,
    cacheControl: false,
    setHeaders(reply, path) {
      // Vite names these public assets by content. The HTML and workers always
      // use the current version, including after a rollback.
      if (/[\\/]assets[\\/][^\\/]+-[\w-]{8,}\.(?:js|css)$/.test(path)) {
        reply.header('Cache-Control', 'public, max-age=31536000, immutable')
      }
    },
  })
  app.setNotFoundHandler((request, reply) => {
    const path = request.url.split('?')[0] ?? ''
    if (path.startsWith('/api/')) return reply.status(404).send({ error: { code: 'not_found', message: '这个接口不存在。' } })
    // Missing chunks and workers must not be cached as a successful HTML page.
    if (!['GET', 'HEAD'].includes(request.method) || path.startsWith('/assets/') || /\.[a-z0-9]+$/i.test(path)) {
      return reply.status(404).send({ error: { code: 'not_found', message: '没有找到请求的资源。' } })
    }
    return reply.type('text/html').sendFile('index.html')
  })
}
await recoverInterruptedTasks()
startCatalogSync(app)
startNotifications(app)
await app.listen({ host: config.HOST, port: config.PORT })
console.log(`Next Chapter API ready at http://127.0.0.1:${config.PORT}`)
for (const signal of ['SIGINT', 'SIGTERM'] as const) process.on(signal, () => { void app.close() })
