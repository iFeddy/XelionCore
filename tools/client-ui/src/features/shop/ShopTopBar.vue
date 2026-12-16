<script setup lang="ts">
import { ref } from 'vue'
import { ArrowUpDown, ChevronDown, Gift, History, Plus, ShoppingBag } from 'lucide-vue-next'
import xcIcon from '../../assets/icons/xc.png'
import scIcon from '../../assets/icons/sc.png'
import { formatCoins, type ShopMode, type SortOption } from './types'

const props = defineProps<{
  sortBy: SortOption
  mode: ShopMode
  xelionCoins: number
  slimeCoins: number
  historyActive?: boolean
}>()

const emit = defineEmits<{
  'update:sortBy': [val: SortOption]
  'update:mode': [val: ShopMode]
  topUp: []
  openHistory: []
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
    <!-- Izquierda: Ordenamiento + Toggle Comprar / Regalar (altura exacta 32px) -->
    <div class="flex items-center gap-3">
      <div class="relative flex items-center h-8">
        <button
          type="button"
          class="box-border h-8 min-w-[140px] px-3 rounded-md bg-[#162036]/90 border border-[#3a558c] text-slate-100 text-[12px] font-bold leading-none flex items-center justify-between gap-2 hover:border-[#c7a14a] cursor-pointer"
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
            class="w-full px-3 py-1.5 text-left text-[12px] font-semibold cursor-pointer"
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

      <!-- Toggle Comprar / Regalar: sin padding interno, botones a ras de 30px + 2px borde = 32px exactos -->
      <div class="box-border h-8 flex items-center rounded-md overflow-hidden border border-[#3a558c] bg-[#101727]/90">
        <button
          type="button"
          class="box-border h-[30px] px-3.5 text-[12px] font-bold leading-none flex items-center gap-1.5 cursor-pointer"
          :class="
            props.mode === 'buy'
              ? 'bg-gradient-to-b from-[#222f86] to-[#113f84] text-[#ffe45e] border-r border-[#c7a14a]/70'
              : 'bg-transparent text-slate-300 hover:text-white border-r border-transparent'
          "
          @click="emit('update:mode', 'buy')"
        >
          <ShoppingBag :size="13" :stroke-width="2.2" class="shrink-0" />
          <span>Comprar</span>
        </button>
        <button
          type="button"
          class="box-border h-[30px] px-3.5 text-[12px] font-bold leading-none flex items-center gap-1.5 cursor-pointer"
          :class="
            props.mode === 'gift'
              ? 'bg-gradient-to-b from-[#222f86] to-[#113f84] text-[#ffe45e] border-l border-[#c7a14a]/70'
              : 'bg-transparent text-slate-300 hover:text-white border-l border-transparent'
          "
          @click="emit('update:mode', 'gift')"
        >
          <Gift :size="13" :stroke-width="2.2" class="shrink-0" />
          <span>Regalar</span>
        </button>
      </div>
    </div>

    <!-- Derecha: SlimeCoins + XelionCoins (+) + Historial (altura exacta 32px) -->
    <div class="flex items-center gap-2.5">
      <!-- SlimeCoins -->
      <div class="relative group flex items-center h-8">
        <div
          class="box-border h-8 min-w-[100px] px-3 rounded-md bg-[#101727]/85 border border-purple-400/45 flex items-center justify-between gap-2"
        >
          <img :src="scIcon" alt="SC" class="w-4 h-4 shrink-0 object-contain pointer-events-none" draggable="false" />
          <span class="text-[12px] font-bold leading-none text-purple-300 tabular-nums">{{ formatCoins(slimeCoins) }}</span>
        </div>
        <span
          class="pointer-events-none opacity-0 group-hover:opacity-100 absolute left-1/2 -translate-x-1/2 top-9 z-40 whitespace-nowrap px-2 py-1 rounded bg-[#0b101b] border border-white/20 text-[11px] font-semibold text-slate-100"
        >
          Slime Coins
        </span>
      </div>

      <!-- XelionCoins + botón "+" -->
      <div class="flex items-center h-8">
        <div class="relative group flex items-center h-8">
          <div
            class="box-border h-8 min-w-[100px] px-3 rounded-l-md bg-[#101727]/85 border border-r-0 border-[#c7a14a]/60 flex items-center justify-between gap-2"
          >
            <img :src="xcIcon" alt="XC" class="w-4 h-4 shrink-0 object-contain pointer-events-none" draggable="false" />
            <span class="text-[12px] font-bold leading-none text-[#ffe45e] tabular-nums">{{ formatCoins(xelionCoins) }}</span>
          </div>
          <span
            class="pointer-events-none opacity-0 group-hover:opacity-100 absolute left-1/2 -translate-x-1/2 top-9 z-40 whitespace-nowrap px-2 py-1 rounded bg-[#0b101b] border border-white/20 text-[11px] font-semibold text-slate-100"
          >
            Xelion Coins
          </span>
        </div>

        <div class="relative group flex items-center h-8">
          <button
            type="button"
            class="box-border w-8 h-8 rounded-r-md border border-[#ffe45e] bg-gradient-to-b from-[#ffe45e] to-[#c7a14a] hover:from-[#fff2a6] hover:to-[#e0b85c] hover:border-white active:from-[#e0b85c] active:to-[#a88232] text-[#0e1936] flex items-center justify-center cursor-pointer"
            @click="emit('topUp')"
          >
            <Plus :size="15" :stroke-width="3" class="shrink-0" />
          </button>
          <span
            class="pointer-events-none opacity-0 group-hover:opacity-100 absolute left-1/2 -translate-x-1/2 top-9 z-40 whitespace-nowrap px-2 py-1 rounded bg-[#0b101b] border border-white/20 text-[11px] font-semibold text-slate-100"
          >
            Agregar
          </span>
        </div>
      </div>

      <!-- Botón Historial (32x32 exactos; activo = solo borde e ícono dorados) -->
      <div class="relative group flex items-center h-8">
        <button
          type="button"
          class="box-border w-8 h-8 rounded-md border flex items-center justify-center cursor-pointer"
          :class="
            props.historyActive
              ? 'bg-[#222f86] border-[#ffe45e] text-[#ffe45e]'
              : 'bg-[#162036]/90 border-[#3a558c] hover:border-slate-300 hover:bg-[#1e2f52] text-slate-200 hover:text-white'
          "
          @click="emit('openHistory')"
        >
          <History :size="15" :stroke-width="2.2" class="shrink-0" />
        </button>
        <span
          class="pointer-events-none opacity-0 group-hover:opacity-100 absolute right-0 top-9 z-40 whitespace-nowrap px-2 py-1 rounded bg-[#0b101b] border border-white/20 text-[11px] font-semibold text-slate-100"
        >
          Historial de Compras
        </span>
      </div>
    </div>
  </header>
</template>
