<script setup lang="ts">
import { ref } from 'vue'
import type { ShopMode, SortOption } from './types'

const props = defineProps<{
  sortBy: SortOption
  mode: ShopMode
  xcBalance: number
  goldBalance: number
  couponBalance: number
}>()

const emit = defineEmits<{
  'update:sortBy': [val: SortOption]
  'update:mode': [val: ShopMode]
  topUp: []
}>()

const sortOpen = ref(false)

const sortLabels: Record<SortOption, string> = {
  default: 'Por defecto',
  price_asc: 'Menor precio',
  price_desc: 'Mayor precio',
  discount: 'Descuento',
}

function selectSort(opt: SortOption) {
  emit('update:sortBy', opt)
  sortOpen.value = false
}
</script>

<template>
  <header class="relative z-20 flex items-center justify-between px-6 pt-4 pb-3 select-none">
    <!-- Izquierda: Ordenamiento + Toggle Comprar / Regalar -->
    <div class="flex items-center gap-3">
      <div class="relative">
        <button
          type="button"
          class="h-8 min-w-[126px] px-3 rounded-md bg-[#162036]/90 border border-[#3a558c] text-slate-100 text-[12px] font-bold flex items-center justify-between gap-2 hover:border-[#c7a14a] transition-colors cursor-pointer"
          @click="sortOpen = !sortOpen"
        >
          <span class="flex items-center gap-1.5">
            <svg class="w-2.5 h-2.5 text-[#ffe45e]" viewBox="0 0 10 10" fill="currentColor">
              <path d="M1.5 3L5 7.5L8.5 3H1.5Z" />
            </svg>
            <span>{{ sortLabels[props.sortBy] }}</span>
          </span>
        </button>

        <div
          v-if="sortOpen"
          class="absolute left-0 top-9 w-40 rounded-md bg-[#121a2d] border border-[#c7a14a]/70 shadow-xl py-1 z-30"
        >
          <button
            v-for="(label, key) in sortLabels"
            :key="key"
            type="button"
            class="w-full px-3 py-1.5 text-left text-[12px] font-semibold transition-colors cursor-pointer"
            :class="
              props.sortBy === key
                ? 'bg-[#222f86]/70 text-[#ffe45e]'
                : 'text-slate-200 hover:bg-white/[0.07]'
            "
            @click="selectSort(key as SortOption)"
          >
            {{ label }}
          </button>
        </div>
      </div>

      <!-- Toggle Comprar / Regalar -->
      <div class="flex items-center rounded-md overflow-hidden border border-[#3a558c] bg-[#101727]/90 p-[2px]">
        <button
          type="button"
          class="h-7 px-4 text-[12px] font-bold rounded-[4px] transition-colors cursor-pointer"
          :class="
            props.mode === 'buy'
              ? 'bg-gradient-to-b from-[#222f86] to-[#113f84] text-[#ffe45e] border border-[#c7a14a]/70'
              : 'bg-transparent text-slate-300 hover:text-white border border-transparent'
          "
          @click="emit('update:mode', 'buy')"
        >
          Comprar
        </button>
        <button
          type="button"
          class="h-7 px-4 text-[12px] font-bold rounded-[4px] transition-colors cursor-pointer"
          :class="
            props.mode === 'gift'
              ? 'bg-gradient-to-b from-[#222f86] to-[#113f84] text-[#ffe45e] border border-[#c7a14a]/70'
              : 'bg-transparent text-slate-300 hover:text-white border border-transparent'
          "
          @click="emit('update:mode', 'gift')"
        >
          Regalar
        </button>
      </div>
    </div>

    <!-- Derecha: Divisas + Recargar "+" + Latencia -->
    <div class="flex items-center gap-3">
      <!-- Oro -->
      <div
        class="h-7 min-w-[92px] px-2.5 rounded-full bg-[#101727]/85 border border-white/15 flex items-center justify-between gap-2"
      >
        <svg class="w-4 h-4 shrink-0" viewBox="0 0 20 20" fill="none">
          <circle cx="10" cy="10" r="8.5" fill="#f59e0b" stroke="#b45309" stroke-width="1.3" />
          <circle cx="10" cy="10" r="6" fill="#fde047" />
        </svg>
        <span class="text-[12px] font-bold text-[#fde047] tabular-nums">{{ goldBalance }}</span>
      </div>

      <!-- Cupones -->
      <div
        class="h-7 min-w-[72px] px-2.5 rounded-full bg-[#101727]/85 border border-white/15 flex items-center justify-between gap-2"
      >
        <svg class="w-4 h-4 shrink-0" viewBox="0 0 20 20" fill="none">
          <path d="M2.5 6.5H17.5V13.5H2.5V6.5Z" fill="#d97706" stroke="#f3d47a" stroke-width="1.2" />
          <path d="M5 8.5H15V11.5H5V8.5Z" fill="#fef08a" />
        </svg>
        <span class="text-[12px] font-bold text-slate-100 tabular-nums">{{ couponBalance }}</span>
      </div>

      <!-- Xelion Coins + botón "+" -->
      <div class="flex items-center">
        <div
          class="h-7 min-w-[84px] px-2.5 rounded-l-full bg-[#101727]/85 border border-r-0 border-[#c7a14a]/60 flex items-center justify-between gap-2"
        >
          <svg class="w-4 h-4 shrink-0" viewBox="0 0 20 20" fill="none">
            <polygon points="10,2 17,8 10,18 3,8" fill="#38bdf8" stroke="#bae6fd" stroke-width="1.2" />
            <polygon points="10,2 14,8 10,18 6,8" fill="#e0f2fe" />
          </svg>
          <span class="text-[12px] font-bold text-[#bae6fd] tabular-nums">{{ xcBalance }}</span>
        </div>
        <button
          type="button"
          class="w-7 h-7 rounded-r-md bg-gradient-to-b from-[#c7a14a] to-[#8a651d] hover:brightness-115 border border-[#f3d47a] text-[#101727] flex items-center justify-center text-[15px] font-black leading-none transition cursor-pointer"
          title="Recargar Xelion Coins"
          @click="emit('topUp')"
        >
          +
        </button>
      </div>
    </div>
  </header>
</template>
