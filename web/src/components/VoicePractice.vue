<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { Mic, Volume2, Square } from '@lucide/vue'
const props = defineProps<{ question: string; disabled: boolean }>()
const emit = defineEmits<{ transcript: [value: string] }>()
interface Recognition {
  lang: string; continuous: boolean; processLocally: boolean
  onresult: (event: { resultIndex: number; results: ArrayLike<{ isFinal: boolean; 0: { transcript: string } }> }) => void
  onerror: () => void; onend: () => void
  start(): void; abort(): void; stop(): void
}
const browser = window as Window & { SpeechRecognition?: new()=>Recognition; webkitSpeechRecognition?: new()=>Recognition }
const Engine = browser.SpeechRecognition ?? browser.webkitSpeechRecognition
const canDictate = !!Engine && 'processLocally' in Engine.prototype
const synth = window.speechSynthesis
const voices = ref<SpeechSynthesisVoice[]>([])
const state = ref<'idle'|'waiting'|'recording'|'dictating'|'speaking'>('idle')
const audio = ref(''), error = ref(''), seconds = ref(0)
let record: MediaRecorder | undefined, recognition: Recognition | undefined, utterance: SpeechSynthesisUtterance | undefined
let timer: ReturnType<typeof setInterval> | undefined, cycle = 0
function refreshVoices() { voices.value = (synth?.getVoices() ?? []).filter(v=>v.localService && /^zh/i.test(v.lang)) }
function discard() { if (audio.value) URL.revokeObjectURL(audio.value); audio.value='' }
function stop() {
  if (record?.state === 'recording') record.stop()
  if (utterance) synth.cancel()
  utterance = undefined
  recognition?.stop()
  if (timer) clearInterval(timer)
  state.value='idle'
}
function reset() {
  cycle++
  if (recognition) { const old = recognition; recognition = undefined; old.abort() }
  stop(); discard(); error.value=''; seconds.value=0
}
function speak() {
  if (!voices.value[0] || !props.question) return
  const item = utterance = new SpeechSynthesisUtterance(props.question)
  item.lang=voices.value[0].lang;item.voice=voices.value[0]
  item.onend=item.onerror=()=>{ if(utterance===item){utterance=undefined; state.value='idle'} }
  state.value='speaking'; synth.speak(item)
}
function tick() {
  seconds.value=0
  timer=setInterval(()=>{ if(++seconds.value>=180)stop() },1000)
}
async function capture() {
  reset()
  const generation=cycle
  state.value='waiting'
  let stream: MediaStream | undefined
  try {
    stream=await navigator.mediaDevices.getUserMedia({audio:true})
    if(generation!==cycle){ stream.getTracks().forEach(t=>t.stop());return }
    const parts: Blob[]=[]
    const current=record=new MediaRecorder(stream)
    current.ondataavailable=e=>{ if(e.data.size)parts.push(e.data) }
    current.onstop=()=>{
      current.stream.getTracks().forEach(t=>t.stop())
      if(generation!==cycle)return
      if(timer)clearInterval(timer)
      state.value='idle'
      if(parts.length)audio.value=URL.createObjectURL(new Blob(parts,{type:current.mimeType}))
    }
    current.start();state.value='recording';tick()
  }catch{
    stream?.getTracks().forEach(t=>t.stop())
    if(generation===cycle){state.value='idle';error.value='无法录音，请检查麦克风和浏览器权限。'}
  }
}
function dictate() {
  if(!Engine||!canDictate)return
  reset()
  const current=recognition=new Engine()
  current.lang='zh-CN';current.continuous=true;current.processLocally=true
  current.onresult=e=>{
    if(recognition!==current || props.disabled)return
    for(let i=e.resultIndex;i<e.results.length;i++)if(e.results[i].isFinal)emit('transcript',e.results[i][0].transcript)
  }
  current.onerror=()=>{ if(recognition===current)error.value='本机听写不可用，请检查浏览器权限和中文离线语音包。' }
  current.onend=()=>{ if(recognition===current){recognition=undefined;if(timer)clearInterval(timer);state.value='idle'} }
  try {current.start();state.value='dictating';tick()} catch {current.onerror();current.onend()}
}
watch(()=>props.disabled,disabled=>{if(disabled)reset()})
onMounted(()=>{refreshVoices();synth?.addEventListener('voiceschanged',refreshVoices)})
onUnmounted(()=>{reset();synth?.removeEventListener('voiceschanged',refreshVoices)})
</script>
<template>
  <details @toggle="!($event.target as HTMLDetailsElement).open && reset()">
    <summary>语音练习 · 本机处理</summary>
    <p class="fine-print">每次最多 3 分钟。录音仅在本页回放，收起后清除。听写需要浏览器支持本地中文识别，文字需核对后再发送。</p>
    <div v-if="state==='idle'" class="row">
      <button v-if="question && voices.length" type="button" class="text-button" :disabled="disabled" @click="speak"><Volume2 :size="15"/>朗读上个问题</button>
      <button type="button" class="text-button" :disabled="disabled" @click="capture"><Mic :size="15"/>{{ audio ? '重新录音' : '录音自练' }}</button>
      <button v-if="canDictate" type="button" class="text-button" :disabled="disabled" @click="dictate">本机听写到回答框</button>
      <button v-if="audio" type="button" class="text-button" @click="discard">清除录音</button>
    </div>
    <button v-else type="button" class="button small" @click="state==='waiting'?reset():stop()"><Square :size="12"/>停止 {{ seconds }} 秒</button>
    <audio v-if="audio" controls :src="audio"/>
    <p v-if="error" role="alert" class="error">{{error}}</p>
  </details>
</template>
<style scoped>
details{margin:10px 0}summary{cursor:pointer;color:var(--primary)}p{margin:8px 0}audio{width:100%;margin-top:10px}.row{flex-wrap:wrap;gap:14px}
</style>
