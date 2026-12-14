// Only on-device recognition is allowed. Never fall back to remote transcription.
interface Recognition {
  lang: string
  continuous: boolean
  interimResults: boolean
  processLocally: boolean
  onresult: (event: { resultIndex: number; results: ArrayLike<{ isFinal: boolean; 0: { transcript: string } }> }) => void
  onerror: () => void
  onend: () => void
  start(): void
  abort(): void
  stop(): void
}

const browser = window as Window & { SpeechRecognition?: new()=>Recognition; webkitSpeechRecognition?: new()=>Recognition }
const Engine = browser.SpeechRecognition ?? browser.webkitSpeechRecognition
export const canDictate = !!Engine && 'processLocally' in Engine.prototype

export function localRecognition(final: (text: string) => void, interim: (text: string) => void, fail: () => void, end: () => void) {
  if (!Engine || !canDictate) throw new Error('Local speech unavailable')
  const input = new Engine()
  input.lang = 'zh-CN'
  input.continuous = true
  input.interimResults = true
  input.processLocally = true
  if (!input.processLocally) throw new Error('Local speech unavailable')
  input.onresult = event => {
    let draft = ''
    for (let i = event.resultIndex; i < event.results.length; i++) {
      const result = event.results[i]
      if (result.isFinal) final(result[0].transcript)
      else draft += result[0].transcript
    }
    interim(draft)
  }
  input.onend = end
  input.onerror = fail
  return input
}

export function release(stream?: MediaStream) {
  stream?.getTracks().forEach(track => track.stop())
}

export function recordAnswer(stream: MediaStream, ready: (clip: Blob) => void, fail: () => void) {
  const recorder = new MediaRecorder(stream, { videoBitsPerSecond: 1_000_000, audioBitsPerSecond: 64000 })
  const parts: Blob[] = []
  recorder.ondataavailable = event => { if (event.data.size) parts.push(event.data) }
  recorder.onerror = fail
  recorder.onstop = () => {
    release(stream)
    if (parts.length) ready(new Blob(parts, { type: recorder.mimeType }))
    else fail()
  }
  recorder.start(1000)
  return recorder
}
