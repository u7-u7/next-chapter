import 'dotenv/config'
import { z } from 'zod'

export function siteOrigin(value: string) {
  const url = new URL(value)
  const loopback = ['localhost', '127.0.0.1', '[::1]'].includes(url.hostname)
  if (url.username || url.password || url.pathname !== '/' || url.search || url.hash || url.port === '0' ||
      (url.protocol !== 'https:' && !(url.protocol === 'http:' && loopback))) {
    throw new Error('APP_ORIGIN 应为 HTTPS 站点根地址，本机回环地址可使用 HTTP。')
  }
  return url.origin
}

const env = z.object({
  DATABASE_URL: z.string().min(1), RAG_BASE_URL: z.string().url(),
  APP_ENCRYPTION_KEY: z.string().regex(/^[a-fA-F0-9]{64}$/),
  PORT: z.coerce.number().default(18100), HOST: z.string().default('127.0.0.1'), APP_ORIGIN: z.string().url().default('http://127.0.0.1:16200'),
}).safeParse(process.env)
if (!env.success) throw new Error('运行配置缺失或格式不正确，请核对 .env 中的数据库、资料服务与加密配置。')
export const config = { ...env.data, APP_ORIGIN: siteOrigin(env.data.APP_ORIGIN) }
