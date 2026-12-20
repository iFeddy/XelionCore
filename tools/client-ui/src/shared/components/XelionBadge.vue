<script setup lang="ts">
withDefaults(
  defineProps<{
    tone?: 'gold' | 'blue' | 'green' | 'slate'
  }>(),
  {
    tone: 'slate',
  }
)
</script>

<template>
  <span
    class="inline-flex items-center px-2 py-0.5 rounded text-[11px] font-medium border"
    :class="{
      'bg-amber-500/15 text-amber-300 border-amber-400/40': tone === 'gold',
      'bg-blue-500/15 text-blue-300 border-blue-400/40': tone === 'blue',
      'bg-emerald-500/15 text-emerald-300 border-emerald-400/40': tone === 'green',
      'bg-slate-700/50 text-slate-300 border-slate-600': tone === 'slate',
    }"
  >
    <slot />
  </span>
</template>
