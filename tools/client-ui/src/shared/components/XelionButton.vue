<script setup lang="ts">
withDefaults(
  defineProps<{
    variant?: 'primary' | 'secondary' | 'danger'
    size?: 'sm' | 'md'
    block?: boolean
    disabled?: boolean
  }>(),
  {
    variant: 'primary',
    size: 'md',
    block: false,
    disabled: false,
  },
)
</script>

<template>
  <button
    type="button"
    :disabled="disabled"
    class="inline-flex items-center justify-center gap-1.5 rounded-md border tracking-wide transition-colors cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
    :class="[
      block ? 'w-full' : '',
      size === 'sm' ? 'h-6 px-3 text-[11px]' : 'h-8 px-4 text-[12px]',
      variant === 'primary'
        ? 'border-[#ffe45e] bg-gradient-to-b from-[#ffe45e] to-[#c7a14a] hover:from-[#fff2a6] hover:to-[#e0b85c] hover:border-white active:from-[#e0b85c] active:to-[#a88232] font-extrabold text-[#0e1936]'
        : variant === 'danger'
          ? 'border-red-400/80 bg-gradient-to-b from-red-600 to-red-800 hover:from-red-500 hover:to-red-700 font-bold text-white'
          : 'border-[#3a558c] bg-[#152244] hover:border-[#c7a14a] hover:text-white font-bold text-slate-200',
    ]"
  >
    <slot />
  </button>
</template>
