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
  await app.register(staticFiles, { root: webRoot })
  app.setNotFoundHandler((request, reply) => request.url.startsWith('/api/')
    ? reply.status(404).send({ error: { code: 'not_found', message: '这个接口不存在。' } })
    : reply.type('text/html').sendFile('index.html'))
}
await recoverInterruptedTasks()
startCatalogSync(app)
startNotifications(app)
await app.listen({ host: config.HOST, port: config.PORT })
console.log(`Next Chapter API ready at http://127.0.0.1:${config.PORT}`)
for (const signal of ['SIGINT', 'SIGTERM'] as const) process.on(signal, () => { void app.close() })
