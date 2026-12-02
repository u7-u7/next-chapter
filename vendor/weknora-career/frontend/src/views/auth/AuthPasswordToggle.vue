<script setup lang="ts">
defineProps<{
  inputId: string
  label: string
  revealed: boolean
  disabled: boolean
}>()
const emit = defineEmits<{ toggle: [] }>()
</script>

<template>
  <button type="button" class="auth-password-toggle" :aria-label="label" :aria-controls="inputId"
    :aria-pressed="revealed" :disabled="disabled" @click.stop="emit('toggle')">
    <t-icon :name="revealed ? 'browse' : 'browse-off'" aria-hidden="true" />
  </button>
</template>

<style scoped>
.auth-password-toggle {
  display: inline-grid;
  width: 32px;
  height: 32px;
  place-items: center;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-secondary);
  cursor: pointer;
}
.auth-password-toggle:focus-visible {
  outline: 2px solid var(--td-text-color-primary);
  outline-offset: 1px;
}
.auth-password-toggle:disabled {
  cursor: not-allowed;
  opacity: .55;
}
</style>
