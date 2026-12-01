import { createCipheriv, createDecipheriv, randomBytes } from 'node:crypto'
export function seal(key: Buffer, owner: string, provider: string, revision: number, plain: string): string {
  const nonce = randomBytes(12)
  const cipher = createCipheriv('aes-256-gcm', key, nonce)
  cipher.setAAD(Buffer.from(`next-chapter/v1:${owner}:${provider}:${revision}`))
  const data = Buffer.concat([cipher.update(plain, 'utf8'), cipher.final()])
  return Buffer.concat([nonce, cipher.getAuthTag(), data]).toString('base64')
}
export function unseal(key: Buffer, owner: string, provider: string, revision: number, envelope: string): string {
  const bytes = Buffer.from(envelope, 'base64')
  const decipher = createDecipheriv('aes-256-gcm', key, bytes.subarray(0, 12))
  decipher.setAAD(Buffer.from(`next-chapter/v1:${owner}:${provider}:${revision}`))
  decipher.setAuthTag(bytes.subarray(12, 28))
  return Buffer.concat([decipher.update(bytes.subarray(28)), decipher.final()]).toString('utf8')
}
