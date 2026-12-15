<script setup lang="ts">
import { SIDEBAR_CATEGORIES, type SidebarCategory } from './types'

defineProps<{
  activeCategory: SidebarCategory
}>()

const emit = defineEmits<{
  'update:activeCategory': [cat: SidebarCategory]
  back: []
  openRewards: []
}>()
</script>

<template>
  <aside
    class="relative w-[16%] min-w-[176px] max-w-[235px] h-full shrink-0 flex flex-col justify-between overflow-hidden select-none"
    style="
      background: linear-gradient(180deg, rgba(18, 34, 72, 0.86) 0%, rgba(11, 22, 48, 0.92) 100%);
      border-right: 1px solid rgba(147, 197, 253, 0.18);
    "
  >
    <!-- Botón superior Volver -->
    <div class="relative z-10 pt-4 px-4 pb-3 border-b border-white/[0.08]">
      <button
        type="button"
        class="group flex items-center gap-2.5 text-slate-200 hover:text-[#ffe45e] transition-colors cursor-pointer"
        @click="emit('back')"
      >
        <span class="relative flex items-center justify-center w-7 h-7">
          <svg class="w-7 h-7" viewBox="0 0 28 28" fill="none">
            <rect
              x="14"
              y="2.5"
              width="16"
              height="16"
              rx="2"
              transform="rotate(45 14 2.5)"
              fill="#1a2744"
              stroke="#c7a14a"
              stroke-width="1.2"
            />
            <path
              d="M15.8 9.5L11.2 14L15.8 18.5"
              stroke="#ffe45e"
              stroke-width="2"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        </span>
        <span class="text-[14px] font-bold tracking-wide [text-shadow:0_1px_2px_rgba(0,0,0,0.8)]">
          Volver
        </span>
      </button>
    </div>

    <!-- Categorías verticales -->
    <nav class="relative z-10 flex-1 flex flex-col justify-center gap-1.5 px-2.5">
      <button
        v-for="cat in SIDEBAR_CATEGORIES"
        :key="cat.id"
        type="button"
        class="relative w-full h-[40px] px-4 rounded-md flex items-center justify-center text-[13px] font-bold tracking-wide transition-colors cursor-pointer"
        :class="
          activeCategory === cat.id
            ? 'text-[#ffe45e] border border-[#c7a14a] [text-shadow:0_1px_1px_rgba(0,0,0,0.9)]'
            : 'text-slate-300 hover:text-white hover:bg-white/[0.06] border border-transparent'
        "
        :style="
          activeCategory === cat.id
            ? 'background: linear-gradient(90deg, #222f86 0%, #1a346b 55%, #113f84 100%); box-shadow: 0 3px 12px rgba(17, 63, 132, 0.5), inset 0 1px 0 rgba(147, 197, 253, 0.35);'
            : ''
        "
        @click="emit('update:activeCategory', cat.id)"
      >
        <span
          v-if="activeCategory === cat.id"
          class="absolute left-0 top-1.5 bottom-1.5 w-[3px] rounded-r bg-[#ffe45e]"
        />

        <span>{{ cat.label }}</span>

        <span
          v-if="cat.hasBadge"
          class="absolute top-1.5 right-2.5 w-2.5 h-2.5 rounded-full bg-[#ef4444] border-[1.5px] border-slate-100"
        />
      </button>
    </nav>

    <!-- Acción inferior -->
    <div class="relative z-10 px-3 pb-4 pt-3 border-t border-white/[0.08]">
      <button
        type="button"
        class="w-full py-2 px-3 rounded-md flex items-center justify-center gap-1.5 text-[11px] font-bold tracking-wide text-[#f3d47a] hover:text-[#ffe45e] bg-[#162036]/80 hover:bg-[#1e2f52] border border-[#c7a14a]/50 transition-colors cursor-pointer"
        @click="emit('openRewards')"
      >
        <svg class="w-3.5 h-3.5 shrink-0" viewBox="0 0 16 16" fill="none">
          <rect x="2" y="4" width="12" height="10" rx="1.5" stroke="currentColor" stroke-width="1.3" />
          <path d="M2 7.5H14M8 4V14" stroke="currentColor" stroke-width="1.2" />
        </svg>
        <span>Asistencia Diaria</span>
      </button>
    </div>
  </aside>
</template>
