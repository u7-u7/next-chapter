import { readFile } from 'node:fs/promises'
import { homedir } from 'node:os'
import { resolve } from 'node:path'
import { config } from '../server/src/config.js'
import { initializeDatabase, ownerId, pool } from '../server/src/db.js'
import { RagClient } from '../server/src/rag/client.js'
import { getSettings, putCredential } from '../server/src/settings.js'

const accountPath = process.argv[2] || resolve(homedir(), '.local/state/weknora-career/studio-rag/owner.private.json')
try {
  const account: { email?: string; password?: string } = JSON.parse(await readFile(accountPath, 'utf8'))
  if (!account.email || !account.password || !process.env.DEEPSEEK_API_KEY) throw new Error('missing_local_configuration')
  const session = await new RagClient(config.RAG_BASE_URL).login(account.email, account.password)
  await initializeDatabase()
  const owner = ownerId(session.user)
  const current = (await getSettings(owner)).providers.find(provider => provider.id === 'deepseek')!
  if (current.revision === 0) {
    await putCredential(owner, 'deepseek', 0, process.env.DEEPSEEK_API_KEY)
    console.log('DeepSeek Key imported into the authenticated local account only. No model request was made.')
  } else console.log('The account already has a credential decision; it was preserved, including a disabled key.')
} catch {
  console.error('Local bootstrap did not complete. Provide a private JSON account file with email/password and configure .env; no credentials were printed.')
  process.exitCode = 1
} finally { await pool.end() }
