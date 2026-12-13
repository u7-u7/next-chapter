<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Check, Search, X } from '@lucide/vue'

interface Choice { value: string; label: string; count?: number }
const props = defineProps<{ title: string; options: Choice[]; selected?: string; resetLabel?: string }>()
const emit = defineEmits<{ choose: [value: string]; close: [] }>()
const dialog = ref<HTMLDialogElement>()
const term = ref(''), limit = ref(60)
const matches = computed(() => props.options.filter(option => option.label.toLocaleLowerCase().includes(term.value.trim().toLocaleLowerCase())))
const visible = computed(() => matches.value.slice(0, limit.value))

onMounted(() => dialog.value?.showModal())
onBeforeUnmount(() => dialog.value?.close())
</script>

<template>
  <dialog ref="dialog" class="catalog-picker" aria-labelledby="catalog-picker-heading" @keydown.esc.capture.prevent.stop="emit('close')" @cancel.prevent="emit('close')" @click.self="emit('close')">
    <div class="picker-body">
      <header><h2 id="catalog-picker-heading">选择{{ title }}</h2><button type="button" class="icon-button" aria-label="关闭选择器" @click="emit('close')"><X :size="20"/></button></header>
      <label v-if="options.length > 8" class="picker-search">
        <Search :size="18" aria-hidden="true"/>
        <input v-model="term" type="search" :aria-label="`搜索${title}`" :placeholder="`搜索${title}…`" autofocus @input="limit = 60"/>
      </label>
      <div class="picker-options" :aria-label="title">
        <button type="button" :aria-pressed="!selected" @click="emit('choose', '')">{{ resetLabel || '全部' + title }}<Check v-if="!selected" :size="16"/></button>
        <button v-for="item in visible" :key="item.value" type="button" :aria-pressed="selected === item.value" @click="emit('choose', item.value)">
          <span>{{ item.label }}</span><Check v-if="selected === item.value" :size="16"/><small v-else-if="item.count !== undefined">{{ item.count.toLocaleString('zh-CN') }}</small>
        </button>
        <p v-if="!matches.length" role="status">没有找到匹配的{{ title }}，试试其他关键词。</p>
        <button v-if="matches.length > visible.length" type="button" class="show-more" @click="limit += 60">显示更多{{ title }}</button>
      </div>
    </div>
  </dialog>
</template>

<style scoped>
.catalog-picker { width: min(36rem, calc(100% - 2rem)); padding: 0; border: 1px solid var(--line); border-radius: 16px; color: var(--ink); background: var(--canvas); box-shadow: 0 16px 60px #35271924; }
.catalog-picker::backdrop { background: #251f184f; }
.picker-body { display: flex; flex-direction: column; gap: 1rem; padding: 1.4rem; max-height: min(72dvh, 42rem); }
.picker-body header, .picker-options button { display: flex; justify-content: space-between; align-items: center; gap: .6rem; }
h2 { margin: 0; font: 400 var(--text-title-lg)/1.4 var(--serif); }
.picker-search { display: flex; align-items: center; gap: .65rem; padding: 0 .8rem; min-height: 46px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); color: var(--muted); }
.picker-search:focus-within { outline: 2px solid var(--primary); outline-offset: 1px; }
.picker-search input { width: 100%; min-width: 0; border: 0; outline: 0; font: inherit; background: transparent; }
.picker-options { display: grid; align-content: start; gap: .35rem; overflow-y: auto; padding: .2rem .35rem .35rem .15rem; overscroll-behavior: contain; }
.picker-options button { width: 100%; text-align: left; min-height: 44px; padding: .55rem .8rem; border: 0; border-radius: 7px; background: transparent; color: var(--body); font-size: var(--text-body); }
.picker-options button:hover { background: var(--soft); }
.picker-options button[aria-pressed="true"] { color: var(--primary); background: #f3e6db; }
.picker-options span { overflow-wrap: anywhere; }
.picker-options small { color: var(--muted); font-size: var(--text-secondary); font-variant-numeric: tabular-nums; }
.picker-options p { color: var(--muted); padding: .5rem .8rem; }
.picker-options .show-more { justify-content: center; color: var(--primary); }
@media (max-width: 600px) { .picker-body { max-height: 82dvh; padding: 1rem; } }
</style>
