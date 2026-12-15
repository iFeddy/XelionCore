<script setup lang="ts">
import { ref } from 'vue'
import { ArrowUpDown, ChevronDown, Gift, Plus, ShoppingBag } from 'lucide-vue-next'
import type { ShopMode, SortOption } from './types'

const props = defineProps<{
  sortBy: SortOption
  mode: ShopMode
  xelionCoins: number
  slimeCoins: number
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
          class="h-8 min-w-[140px] px-3 rounded-md bg-[#162036]/90 border border-[#3a558c] text-slate-100 text-[12px] font-bold flex items-center justify-between gap-2 hover:border-[#c7a14a] transition-colors cursor-pointer"
          @click="sortOpen = !sortOpen"
        >
          <span class="flex items-center gap-1.5">
            <ArrowUpDown :size="13" :stroke-width="2.2" class="text-[#ffe45e] shrink-0" />
            <span>{{ sortLabels[props.sortBy] }}</span>
          </span>
          <ChevronDown :size="13" :stroke-width="2.2" class="text-slate-400 shrink-0" />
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
          class="h-7 px-3.5 text-[12px] font-bold rounded-[4px] flex items-center gap-1.5 transition-colors cursor-pointer"
          :class="
            props.mode === 'buy'
              ? 'bg-gradient-to-b from-[#222f86] to-[#113f84] text-[#ffe45e] border border-[#c7a14a]/70'
              : 'bg-transparent text-slate-300 hover:text-white border border-transparent'
          "
          @click="emit('update:mode', 'buy')"
        >
          <ShoppingBag :size="13" :stroke-width="2.2" />
          <span>Comprar</span>
        </button>
        <button
          type="button"
          class="h-7 px-3.5 text-[12px] font-bold rounded-[4px] flex items-center gap-1.5 transition-colors cursor-pointer"
          :class="
            props.mode === 'gift'
              ? 'bg-gradient-to-b from-[#222f86] to-[#113f84] text-[#ffe45e] border border-[#c7a14a]/70'
              : 'bg-transparent text-slate-300 hover:text-white border border-transparent'
          "
          @click="emit('update:mode', 'gift')"
        >
          <Gift :size="13" :stroke-width="2.2" />
          <span>Regalar</span>
        </button>
      </div>
    </div>

    <!-- Derecha: 2 Monedas de cuenta (sSlimeCoins y sXelionCoins en tUser) -->
    <div class="flex items-center gap-3">
      <!-- SlimeCoins -->
      <div
        class="h-7 min-w-[96px] px-2.5 rounded-full bg-[#101727]/85 border border-emerald-400/40 flex items-center justify-between gap-2"
        title="Slime Coins"
      >
        <svg class="w-4 h-4 shrink-0" viewBox="0 0 20 20" fill="none">
          <circle cx="10" cy="10" r="8.5" fill="#10b981" stroke="#6ee7b7" stroke-width="1.2" />
          <circle cx="7.6" cy="9" r="1.2" fill="#064e3b" />
          <circle cx="12.4" cy="9" r="1.2" fill="#064e3b" />
          <path d="M7.5 12.2C8.3 13.2 11.7 13.2 12.5 12.2" stroke="#064e3b" stroke-width="1.3" stroke-linecap="round" />
        </svg>
        <span class="text-[12px] font-bold text-emerald-300 tabular-nums">{{ slimeCoins }}</span>
      </div>

      <!-- XelionCoins + botón "+" -->
      <div class="flex items-center">
        <div
          class="h-7 min-w-[96px] px-2.5 rounded-l-full bg-[#101727]/85 border border-r-0 border-[#c7a14a]/60 flex items-center justify-between gap-2"
          title="Xelion Coins"
        >
          <svg class="w-4 h-4 shrink-0" viewBox="0 0 20 20" fill="none">
            <polygon points="10,2 17,8 10,18 3,8" fill="#38bdf8" stroke="#bae6fd" stroke-width="1.2" />
            <polygon points="10,2 14,8 10,18 6,8" fill="#e0f2fe" />
          </svg>
          <span class="text-[12px] font-bold text-[#bae6fd] tabular-nums">{{ xelionCoins }}</span>
        </div>
        <button
          type="button"
          class="w-7 h-7 rounded-r-md border border-[#ffe45e] bg-gradient-to-b from-[#ffe45e] to-[#c7a14a] hover:from-[#fff2a6] hover:to-[#e0b85c] hover:border-white active:from-[#e0b85c] active:to-[#a88232] text-[#0e1936] flex items-center justify-center cursor-pointer"
          title="Recargar Xelion Coins"
          @click="emit('topUp')"
        >
          <Plus :size="15" :stroke-width="3" />
        </button>
      </div>
    </div>
  </header>
</template>
