<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import type { ResumeLayout } from '../../../shared/resume-templates'
import { previewBlocks, resumeBlockStyle, resumePage, resumePaperStyle } from '../lib/resumePreview'

const props = defineProps<{ content: string; title: string; layout: ResumeLayout; compact?: boolean }>()
const viewport = ref<HTMLElement | null>(null), paper = ref<HTMLElement | null>(null)
const scale = ref(1), height = ref(resumePage.height)
const blocks = computed(() => previewBlocks(props.content, props.title))
let observer: ResizeObserver | undefined
function measure() {
  if (!viewport.value || !paper.value) return
  scale.value = Math.min(1, Math.max(1, viewport.value.clientWidth) / resumePage.width)
  height.value = Math.max(resumePage.height, paper.value.offsetHeight)
}
watch(() => [props.content, props.title, props.layout], () => { void nextTick(measure) })
onMounted(() => {
  if (typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(measure)
    if (viewport.value) observer.observe(viewport.value)
    if (paper.value) observer.observe(paper.value)
  }
  measure()
})
onUnmounted(() => observer?.disconnect())
</script>

<template>
  <div class="resume-preview" :class="{ compact }" :aria-hidden="compact ? true : undefined">
    <div ref="viewport" class="resume-preview-viewport">
      <div class="resume-preview-stage" :style="{ height: `${height * scale}px`, maxWidth: `${resumePage.width}px` }">
        <article ref="paper" class="resume-preview-paper" :class="[`header-${layout.headerStyle}`, `sections-${layout.sectionStyle}`]" :style="[resumePaperStyle(layout), { transform: `scale(${scale})` }]" :aria-label="compact ? undefined : '简历 A4 连续内容预览'">
          <template v-for="(block, index) in blocks" :key="index">
            <div v-if="block.kind === 'blank'" class="resume-blank" :style="resumeBlockStyle(block, layout)" aria-hidden="true" />
            <component :is="block.kind === 'heading' ? `h${block.level}` : 'p'" v-else class="resume-block" :class="{ 'resume-list': block.kind === 'list' }" :style="resumeBlockStyle(block, layout)">
              <span v-if="block.kind === 'list'" class="resume-bullet" aria-hidden="true">•</span><template v-for="(run, runIndex) in block.runs" :key="runIndex"><strong v-if="run.bold">{{ run.text }}</strong><span v-else>{{ run.text }}</span></template>
            </component>
          </template>
        </article>
      </div>
    </div>
  </div>
</template>

<style scoped>
@font-face{font-family:ChapterResumeSans;src:url('../../../server/assets/fonts/NotoSansSC-Regular.woff2') format('woff2');font-weight:400;font-style:normal;font-display:swap}@font-face{font-family:ChapterResumeSerif;src:url('../../../server/assets/fonts/NotoSerifSC-Regular.woff2') format('woff2');font-weight:400;font-style:normal;font-display:swap}
.resume-preview{min-width:0;max-height:1000px;overflow:auto;padding:14px;background:#ece8e0;border:1px solid var(--line);border-radius:9px}.resume-preview-viewport{width:100%;min-width:0}.resume-preview-stage{position:relative;width:100%;margin:0 auto}.resume-preview-paper{position:absolute;left:0;top:0;background:#fff;transform-origin:left top;box-shadow:0 2px 12px #29251e13;box-sizing:border-box;overflow-wrap:anywhere;font-synthesis:weight}.resume-block{position:relative;white-space:pre-wrap;font-family:inherit;font-weight:400;letter-spacing:0;padding:0;margin-left:0;margin-right:0}.resume-block strong{font-weight:700}.resume-block:is(h1,h2,h3){font-family:inherit;font-weight:600;line-height:1.35}.resume-list{padding-left:17px}.resume-bullet{position:absolute;left:3px}.header-center h1{text-align:center}.header-banner h1{background:var(--resume-accent);color:#fff;padding:12px 15px}.sections-rule h2{color:var(--resume-accent);border-bottom:1.2px solid var(--resume-accent);padding-bottom:5px}.sections-band h2{background:var(--resume-soft);color:var(--resume-accent);padding:5px 9px}.sections-left-bar h2{border-left:4px solid var(--resume-accent);padding-left:10px;color:var(--resume-accent)}.resume-preview.compact{height:240px;padding:0;overflow:hidden;border:0;border-radius:0;background:#fff;pointer-events:none}.compact .resume-preview-paper{box-shadow:none}@media(max-width:600px){.resume-preview{padding:9px;max-height:780px}.resume-preview.compact{height:210px;padding:0}}
</style>
