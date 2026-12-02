<script setup lang="ts">
import { onMounted, ref, useId } from 'vue'

const props = defineProps<{ title: string; busy: boolean; error: string }>()
const emit = defineEmits<{ cancel: []; confirm: [] }>()
const dialog = ref<HTMLDialogElement | null>(null)
const titleId = useId()
const descriptionId = useId()

onMounted(() => dialog.value?.showModal())

function cancel() {
 if (!props.busy) emit('cancel')
}
function confirm() {
 if (!props.busy) emit('confirm')
}
</script>

<template>
 <dialog ref="dialog" class="career-delete-dialog" role="alertdialog" aria-modal="true"
  :aria-labelledby="titleId" :aria-describedby="descriptionId" @cancel.prevent="cancel">
  <h2 :id="titleId">{{ title }}</h2>
  <p :id="descriptionId"><slot /></p>
  <p v-if="error" class="career-error career-notice" role="alert">{{ error }}</p>
  <p v-if="busy" role="status">正在删除…</p>
  <div class="dialog-actions">
   <button type="button" autofocus :aria-disabled="busy" @click="cancel">取消</button>
   <button type="button" class="confirm-delete" :aria-disabled="busy" @click="confirm">确认删除</button>
  </div>
 </dialog>
</template>

<style scoped>
.career-delete-dialog {
 box-sizing: border-box;
 width: min(30rem, calc(100% - 32px));
 max-height: calc(100% - 32px);
 padding: 24px;
 border: 1px solid var(--c-line);
 border-radius: var(--app-radius-xl);
 background: var(--c-surface);
 color: var(--c-text);
 overflow-wrap: anywhere;
}
.career-delete-dialog::backdrop { background: #11182799; }
h2 { margin: 0; font-size: var(--app-text-xl); }
.dialog-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 12px; }
button {
 padding: 8px 14px;
 border: 1px solid var(--c-line);
 border-radius: var(--app-radius-sm);
 background: var(--c-surface);
 color: inherit;
}
.confirm-delete { color: var(--c-danger); }
button[aria-disabled='true'] { opacity: .6; cursor: not-allowed; }
</style>
