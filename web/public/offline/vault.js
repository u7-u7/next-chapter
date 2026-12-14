// Only the encrypted envelope and a random concurrency token leave memory.
const utf8 = new TextEncoder()
export async function deriveKey(secret, salt) {
  const base = await crypto.subtle.importKey('raw', utf8.encode(secret), 'PBKDF2', false, ['deriveKey'])
  return crypto.subtle.deriveKey({ name: 'PBKDF2', salt, hash: 'SHA-256', iterations: 600000 },
    base, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt'])
}

export async function decrypt(key, { iv, data }) {
  const plain = await crypto.subtle.decrypt({ name: 'AES-GCM', iv }, key, data)
  return JSON.parse(new TextDecoder().decode(plain))
}

export async function encrypt(key, salt, contents) {
  const iv = crypto.getRandomValues(new Uint8Array(12))
  const data = await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, utf8.encode(JSON.stringify(contents)))
  return { salt, iv, data, token: crypto.randomUUID() }
}

// Compare and replace in one transaction, including deletion and first creation.
export function vault(change) {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open('next-chapter-offline-experiences', 1)
    open.onupgradeneeded = () => open.result.createObjectStore('encrypted')
    open.onerror = () => reject(open.error)
    open.onsuccess = () => {
      const db = open.result
      const tx = db.transaction('encrypted', change ? 'readwrite' : 'readonly')
      const store = tx.objectStore('encrypted')
      const read = store.get('v1')
      read.onsuccess = () => {
        if (!change) return
        if (read.result?.token !== change.expected) return tx.abort()
        if (change.next) store.put(change.next, 'v1')
        else store.delete('v1')
      }
      tx.oncomplete = () => resolve(read.result)
      tx.onabort = () => reject(tx.error || new Error('此副本已被另一页面修改或清除。请先复制当前文字，再刷新页面。'))
      db.close()
    }
  })
}
