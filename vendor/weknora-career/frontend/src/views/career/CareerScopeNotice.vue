<script setup lang="ts">
defineEmits<{ reload: [] }>()
</script>
<template>
  <section class="career-state" role="alert">
    <h2>账号或工作空间已变化</h2>
    <p>为避免把旧草稿保存到其他账号或空间，已隐藏旧数据、清除未提交的草稿并停止继续操作。请重新加载，确认当前账号与空间后再开始。</p>
    <p>变化前已发出的请求可能已完成；重新加载后请核对，不会在新空间自动重试。</p>
    <t-button theme="primary" @click="$emit('reload')">重新加载并确认当前账号</t-button>
  </section>
</template>
