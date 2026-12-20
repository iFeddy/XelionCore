<script setup lang="ts">
withDefaults(
  defineProps<{
    variant?: 'primary' | 'secondary' | 'danger'
    disabled?: boolean
  }>(),
  {
    variant: 'primary',
    disabled: false,
  }
)
</script>

<template>
  <button
    type="button"
    :disabled="disabled"
    class="px-3 py-1.5 rounded text-xs font-semibold transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
    :class="{
      'bg-amber-500/90 hover:bg-amber-400 text-slate-950': variant === 'primary',
      'bg-slate-800 hover:bg-slate-700 text-slate-100 border border-slate-600': variant === 'secondary',
      'bg-red-600/90 hover:bg-red-500 text-white': variant === 'danger',
    }"
  >
    <slot />
  </button>
</template>
