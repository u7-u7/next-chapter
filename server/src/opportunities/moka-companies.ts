import { createHash } from 'node:crypto'
import { Transform } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import { parse } from 'csv-parse'
import { AppError } from '../errors.js'
import { jobSourceUrl, jobText, objectValue, stringValue } from './normalize.js'
import { validateSourceUrl, type SourceHttp } from './source-http.js'

export const mokaCompaniesMaxBytes = 2 * 1024 * 1024
const companiesUrl = 'https://storage.stapply.ai/jobs/v1/moka/companies.csv'
const columns = ['name', 'slug', 'url']
function failure() { return new AppError(502, 'job_source_companies', 'Moka 企业名目录未通过字段、大小、行数或摘要核验，本次同步未应用。') }
function portal(value: unknown) {
  const safe = jobSourceUrl(value)
  if (!safe) return null
  const url = new URL(safe), match = /^\/(social-recruitment|campus-recruitment)\/([^/]+)\/(\d+)\/?$/.exec(url.pathname)
  if (!['app.mokahr.com', 'hire-r1.mokahr.com'].includes(url.hostname) || url.port || !match) return null
  return { key: `${url.origin}/${match[1]}/${match[2]}/${match[3]}`, tenant: match[2]!, slug: `${url.hostname === 'hire-r1.mokahr.com' ? 'hire-r1/' : ''}${match[2]}/${match[3]}${match[1] === 'campus-recruitment' ? '/campus' : ''}` }
}

/** Only a verified, unambiguous full portal can replace its machine tenant label. */
export async function mokaCompanyNames(manifest: unknown, signal: AbortSignal, http: SourceHttp): Promise<((company: string, sourceUrl: string) => string) | null> {
  const entry = objectValue(objectValue(objectValue(manifest)?.by_ats_companies)?.moka)
  if (!entry) return null
  const url = stringValue(entry.csv), rows = entry.rows, size = entry.size_bytes, sha = stringValue(entry.sha256).toLowerCase()
  if (url !== companiesUrl || !Number.isSafeInteger(rows) || Number(rows) < 1 || Number(rows) > 5000 || !Number.isSafeInteger(size) || Number(size) < 1 || Number(size) > mokaCompaniesMaxBytes || !/^[a-f0-9]{64}$/.test(sha)) throw failure()
  validateSourceUrl(url)
  const { body } = await http(url, { signal, maxBytes: mokaCompaniesMaxBytes })
  const digest = createHash('sha256'), decoder = new TextDecoder('utf-8', { fatal: true }), names = new Map<string, Set<string>>()
  let bytes = 0, count = 0
  const inspect = new Transform({ transform(chunk: Buffer, _encoding, done) {
    try { bytes += chunk.length; if (bytes > Number(size)) throw failure(); decoder.decode(chunk, { stream: true }); digest.update(chunk); done(null, chunk) } catch (error) { done(error instanceof Error ? error : failure()) }
  }, flush(done) { try { decoder.decode(); done() } catch { done(failure()) } } })
  const parser = parse({ bom: true, skip_empty_lines: true, max_record_size: 16 * 1024, columns: (header: string[]) => { if (JSON.stringify(header) !== JSON.stringify(columns)) throw failure(); return header } })
  const transfer = pipeline(body, inspect, parser, { signal }).then(() => null, (error: unknown) => error)
  try {
    for await (const record of parser) {
      signal.throwIfAborted(); count++
      const row = objectValue(record), board = portal(row?.url), name = jobText(row?.name)
      if (count > 5000 || !board || !name || name.length > 500 || stringValue(row?.slug) !== board.slug) throw failure()
      const values = names.get(board.key) ?? new Set<string>(); values.add(name); names.set(board.key, values)
    }
  } catch (error) { parser.destroy(); body.destroy(); await transfer; throw error }
  const error = await transfer
  if (error) throw error
  signal.throwIfAborted()
  if (bytes !== size || count !== rows || digest.digest('hex') !== sha) throw failure()
  return (company, sourceUrl) => {
    const board = portal(sourceUrl), values = board ? names.get(board.key) : undefined
    return board && company === board.tenant && values?.size === 1 ? values.values().next().value! : company
  }
}
