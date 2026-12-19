<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { Mic, Volume2, Video, Square } from '@lucide/vue'
import { canDictate, localRecognition, recordAnswer, release } from '../lib/interviewMedia'

const props = defineProps<{ question: string; disabled: boolean; turn: number }>()
const emit = defineEmits<{ transcript: [value: string] }>()
const synth = window.speechSynthesis
const voices = ref<SpeechSynthesisVoice[]>([])
const panel = ref<HTMLDetailsElement>(), camera = ref<HTMLVideoElement>()
const state = ref<'idle'|'waiting'|'recording'|'dictating'|'speaking'|'finishing'>('idle')
const clip = ref(''), video = ref(false), error = ref(''), seconds = ref(0), caption = ref('')
const autoRead = ref(false), autoListen = ref(false), transcribe = ref(false)
let record: MediaRecorder | undefined, recognition: ReturnType<typeof localRecognition> | undefined
let utterance: SpeechSynthesisUtterance | undefined
let timer: ReturnType<typeof setInterval> | undefined, cycle = 0
function refreshVoices() { voices.value = (synth?.getVoices() ?? []).filter(v => v.localService && /^zh/i.test(v.lang)) }
function discard() {
  if (clip.value) URL.revokeObjectURL(clip.value)
  clip.value = ''
}
function stop() {
  clearInterval(timer)
  if (utterance) { utterance = undefined; synth.cancel() }
  if (camera.value) camera.value.srcObject = null
  if (recognition && state.value !== 'finishing') recognition.stop()
  if (record?.state === 'recording') {
    record.stop()
  } else release(record?.stream)
  state.value = record || recognition ? 'finishing' : 'idle'
}
function reset() {
  cycle++
  if (recognition) { const old = recognition; recognition = undefined; old.abort() }
  stop()
  release(record?.stream)
  record = undefined
  state.value = 'idle'
  discard()
  error.value = ''; caption.value = ''; seconds.value = 0
}
function close() {
  autoRead.value = false
  autoListen.value = false
  readTurn = 0
  transcribe.value = false
  reset()
}
function speak() {
  if (!voices.value[0] || !props.question || props.disabled || document.hidden) return
  const item = utterance = new SpeechSynthesisUtterance(props.question)
  item.lang = voices.value[0].lang
  item.voice = voices.value[0]
  item.onerror = () => {
    if (utterance === item) { utterance = undefined; state.value = 'idle'; error.value = '朗读失败，请查看文字问题。' }
  }
  item.onend = () => {
    if (utterance !== item) return
    utterance = undefined
    state.value = 'idle'
    if (autoListen.value && autoRead.value && panel.value?.open && !document.hidden && !props.disabled) dictate()
  }
  state.value = 'speaking'
  synth.speak(item)
}
function tick() {
  timer = setInterval(() => { if (++seconds.value >= 180) stop() }, 1000)
}
function listen() {
  const failed = () => { error.value = '本机听写不可用，请检查中文离线语音包和麦克风权限，或手动输入。' }
  try {
    const input = localRecognition(
      text => { if (recognition === input && !props.disabled) emit('transcript', text) },
      text => { if (recognition === input) caption.value = text },
      () => { if (recognition === input) failed() },
      () => {
        if (recognition !== input) return
        recognition = undefined
        caption.value = ''
        if (!record) { clearInterval(timer); state.value = 'idle' }
      },
    )
    recognition = input
    input.start()
  } catch { recognition = undefined; failed() }
}
function dictate() {
  reset()
  listen()
  if (recognition) { state.value = 'dictating'; tick() }
}
async function capture(withVideo: boolean) {
  reset()
  const generation = cycle
  state.value = 'waiting'
  video.value = withVideo
  let stream: MediaStream | undefined
  const fail = () => {
    if (generation !== cycle) return
    reset()
    error.value = withVideo ? '无法录制视频，请检查摄像头、麦克风和浏览器权限。' : '无法录音，请检查麦克风和浏览器权限。'
  }
  try {
    stream = await navigator.mediaDevices.getUserMedia({
      audio: true, video: withVideo && { facingMode: 'user', width: { ideal: 640 }, height: { ideal: 480 } },
    })
    if (generation !== cycle) { release(stream); return }
    if (props.disabled || document.hidden) { release(stream); close(); return }
    if (withVideo && camera.value) camera.value.srcObject = stream
    for (const track of stream.getTracks()) track.onended = () => { if (generation === cycle) stop() }
    record = recordAnswer(stream, blob => {
      if (generation !== cycle) return
      record = undefined
      stop()
      clip.value = URL.createObjectURL(blob)
    }, fail)
    state.value = 'recording'
    if (transcribe.value) listen()
    tick()
  } catch { release(stream); fail() }
}
function background() { if (document.hidden) close() }
watch(autoRead, enabled => { if (!enabled) { autoListen.value = false; readTurn = 0 } })
watch(() => props.disabled, disabled => { if (disabled) reset() })
let readTurn = 0
watch(() => props.turn, turn => { if (autoRead.value) readTurn = turn })
watch([() => props.disabled, () => props.turn], () => {
  if (autoRead.value && readTurn && readTurn === props.turn && !props.disabled && state.value === 'idle') {
    readTurn = 0
    speak()
  }
}, { flush: 'post' })
onMounted(() => {
  refreshVoices()
  synth?.addEventListener('voiceschanged', refreshVoices)
  document.addEventListener('visibilitychange', background)
  window.addEventListener('pagehide', close)
})
onUnmounted(() => {
  close()
  synth?.removeEventListener('voiceschanged', refreshVoices)
  document.removeEventListener('visibilitychange', background)
  window.removeEventListener('pagehide', close)
})
</script>
<template>
  <details ref="panel" @toggle="!panel?.open && close()">
    <summary>语音与视频面试 · 本机处理</summary>
    <p class="fine-print">每轮最多 3 分钟。音视频只在本页回放，收起、切到后台或发送时清除。模型只收到你预览并确认的文字。</p>
    <blockquote v-if="question">{{ question }}</blockquote>
    <div class="options">
      <label v-if="voices.length"><input type="checkbox" v-model="autoRead" :disabled="disabled"> 自动朗读本场后续问题</label>
      <label v-if="autoRead && canDictate"><input type="checkbox" v-model="autoListen" :disabled="disabled"> 每次朗读结束后自动开启麦克风听写</label>
      <label v-if="canDictate"><input type="checkbox" v-model="transcribe" :disabled="disabled || state !== 'idle'"> 录制时实时听写到回答框</label>
    </div>
    <p v-if="!voices.length || !canDictate" class="fine-print">朗读和听写需要浏览器支持本机中文语音。缺少语音包时可录制回放并手动输入。</p>
    <video v-show="video && state === 'recording'" ref="camera" class="mirror" autoplay muted playsinline aria-label="本机摄像头预览"/>
    <div v-if="state === 'idle'" class="options">
      <button v-if="question && voices.length" type="button" class="text-button" :disabled="disabled" @click="speak"><Volume2 :size="15"/>朗读上个问题</button>
      <button type="button" class="text-button" :disabled="disabled" @click="capture(false)"><Mic :size="15"/>录音自练</button>
      <button type="button" class="text-button" :disabled="disabled" @click="capture(true)"><Video :size="15"/>视频回答</button>
      <button v-if="canDictate" type="button" class="text-button" :disabled="disabled" @click="dictate">实时语音回答</button>
      <button v-if="clip" type="button" class="text-button" @click="discard">清除{{ video ? '视频' : '录音' }}</button>
    </div>
    <button v-else type="button" class="button small" @click="state === 'waiting' || state === 'finishing' ? reset() : stop()">
      <Square :size="12"/>{{ state === 'waiting' ? '取消授权等待' : state === 'finishing' ? '放弃本次录制' : state === 'speaking' ? '停止朗读' : '停止回答 · ' + seconds + ' 秒' }}
    </button>
    <p v-if="caption" class="caption">{{ caption }}</p>
    <template v-if="clip">
      <video v-if="video" controls playsinline :src="clip" aria-label="视频回答回放"/>
      <audio v-else controls :src="clip"/>
    </template>
    <p v-if="error" role="alert" class="error">{{ error }}</p>
  </details>
</template>
<style scoped>
details{margin:10px 0;padding:14px;border:1px solid var(--line);border-radius:10px}
summary{cursor:pointer;color:var(--primary)}
p,blockquote{margin:10px 0}
blockquote,.caption{background:var(--soft);border-radius:8px;padding:12px;overflow-wrap:anywhere;max-height:12rem;overflow:auto;white-space:pre-wrap}
video,audio{display:block;width:100%;margin:12px auto}
video{max-width:32rem;max-height:48vh;background:#171d1b;border-radius:10px}
.mirror{transform:scaleX(-1)}
.options{display:flex;align-items:center;flex-wrap:wrap;gap:12px;margin:8px 0;font-size:var(--text-secondary)}
input{accent-color:var(--primary)}
</style>
