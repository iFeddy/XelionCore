<script setup lang="ts">
import { computed } from 'vue'
import { Check, X } from 'lucide-vue-next'

export type NoticeVariant = 'success' | 'error' | 'info'

const props = defineProps<{
  title: string
  message: string
  variant: NoticeVariant
  highlight?: string
}>()

const emit = defineEmits<{
  close: []
}>()

const messageParts = computed<{ before: string; match: string; after: string } | null>(() => {
  const h = props.highlight?.trim()
  if (!h) return null
  const idx = props.message.indexOf(h)
  if (idx === -1) return null
  return {
    before: props.message.slice(0, idx),
    match: h,
    after: props.message.slice(idx + h.length),
  }
})
</script>

<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/65 select-none"
    @click.self="emit('close')"
  >
    <div
      class="w-[360px] rounded-xl border border-[#c7a14a] overflow-hidden"
      style="background: linear-gradient(180deg, #1b2c57 0%, #101b38 60%, #0b1328 100%)"
    >
      <!-- Header compacto -->
      <div
        class="px-3.5 py-1.5 flex items-center justify-between border-b border-white/10"
        style="background: linear-gradient(90deg, #222f86 0%, #152b63 100%)"
      >
        <div class="flex items-center gap-1.5 text-[12px] font-bold text-slate-100">
          <Check v-if="variant === 'success'" :size="14" :stroke-width="2.6" class="shrink-0" />
          <svg
            v-else-if="variant === 'error'"
            width="14"
            height="14"
            viewBox="-1 -1 26 26"
            fill="none"
            stroke="currentColor"
            stroke-width="2.3"
            stroke-linecap="round"
            stroke-linejoin="round"
            class="shrink-0"
          >
            <path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3" />
            <path d="M12 9v4" />
            <circle cx="12" cy="17" r="1.2" fill="currentColor" stroke="none" />
          </svg>
          <svg
            v-else
            width="14"
            height="14"
            viewBox="-1 -1 26 26"
            fill="none"
            stroke="currentColor"
            stroke-width="2.3"
            stroke-linecap="round"
            stroke-linejoin="round"
            class="shrink-0"
          >
            <circle cx="12" cy="12" r="10" />
            <path d="M12 16v-4" />
            <circle cx="12" cy="8" r="1.2" fill="currentColor" stroke="none" />
          </svg>
          <span>{{ title }}</span>
        </div>
        <button
          type="button"
          class="w-5 h-5 rounded flex items-center justify-center text-slate-300 hover:text-white hover:bg-white/10 cursor-pointer"
          @click="emit('close')"
        >
          <X :size="13" :stroke-width="2.4" class="shrink-0" />
        </button>
      </div>

      <!-- Body -->
      <div class="px-5 py-5 flex flex-col items-center text-center gap-3">
        <Check
          v-if="variant === 'success'"
          :size="42"
          :stroke-width="2.6"
          class="shrink-0 text-emerald-400"
        />
        <svg
          v-else-if="variant === 'error'"
          width="42"
          height="42"
          viewBox="-1 -1 26 26"
          fill="none"
          stroke="currentColor"
          stroke-width="2.2"
          stroke-linecap="round"
          stroke-linejoin="round"
          class="shrink-0 text-red-400"
        >
          <path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3" />
          <path d="M12 9v4" />
          <circle cx="12" cy="17" r="1.2" fill="currentColor" stroke="none" />
        </svg>
        <svg
          v-else
          width="42"
          height="42"
          viewBox="-1 -1 26 26"
          fill="none"
          stroke="currentColor"
          stroke-width="2.2"
          stroke-linecap="round"
          stroke-linejoin="round"
          class="shrink-0 text-[#ffe45e]"
        >
          <circle cx="12" cy="12" r="10" />
          <path d="M12 16v-4" />
          <circle cx="12" cy="8" r="1.2" fill="currentColor" stroke="none" />
        </svg>

        <p class="text-[13px] leading-relaxed text-slate-100">
          <template v-if="messageParts">
            {{ messageParts.before }}<span class="text-[#ffe45e] font-bold">{{ messageParts.match }}</span>{{ messageParts.after }}
          </template>
          <template v-else>
            {{ message }}
          </template>
        </p>
      </div>

      <!-- Footer -->
      <div class="px-5 pb-4 pt-1 flex items-center justify-center">
        <button
          type="button"
          class="h-8 min-w-[116px] px-6 rounded-md border border-[#ffe45e] bg-gradient-to-b from-[#ffe45e] to-[#c7a14a] hover:from-[#fff2a6] hover:to-[#e0b85c] hover:border-white active:from-[#e0b85c] active:to-[#a88232] flex items-center justify-center text-[12px] font-extrabold text-[#0e1936] cursor-pointer"
          @click="emit('close')"
        >
          Aceptar
        </button>
      </div>
    </div>
  </div>
</template>
