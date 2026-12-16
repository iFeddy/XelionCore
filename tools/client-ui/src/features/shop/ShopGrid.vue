<script setup lang="ts">
import { computed } from 'vue'
import { ChevronLeft, ChevronRight } from 'lucide-vue-next'
import ShopCard from './ShopCard.vue'
import type { CurrencyType, ResolvedShopItem, ShopMode } from './types'

const props = defineProps<{
  items: ResolvedShopItem[]
  mode: ShopMode
  preferSlimeCoins?: boolean
  page: number
  totalPages: number
  totalItems: number
}>()

const emit = defineEmits<{
  buy: [item: ResolvedShopItem, currency: CurrencyType]
  hoverStart: [item: ResolvedShopItem, ev: MouseEvent]
  hoverMove: [ev: MouseEvent]
  hoverEnd: []
  'update:page': [page: number]
}>()

const visiblePages = computed<number[]>(() => {
  const total = props.totalPages
  const cur = props.page
  if (total <= 7) {
    return Array.from({ length: total }, (_, i) => i + 1)
  }
  const start = Math.max(1, Math.min(cur - 2, total - 4))
  const end = Math.min(total, start + 4)
  const pages: number[] = []
  for (let p = start; p <= end; p++) pages.push(p)
  return pages
})

function goTo(p: number) {
  const clamped = Math.max(1, Math.min(props.totalPages, p))
  if (clamped !== props.page) {
    emit('hoverEnd')
    emit('update:page', clamped)
  }
}
</script>

<template>
  <div class="flex-1 min-h-0 flex flex-col px-6 pb-3 overflow-hidden">
    <div class="shop-scroll-area flex-1 min-h-0 overflow-y-auto">
      <div v-if="items.length > 0" class="grid grid-cols-6 gap-2.5 pt-2 pr-2">
        <ShopCard
          v-for="item in items"
          :key="item.id"
          :item="item"
          :mode="mode"
          :prefer-slime-coins="preferSlimeCoins"
          @buy="(it, c) => emit('buy', it, c)"
          @hover-start="(it, ev) => emit('hoverStart', it, ev)"
          @hover-move="(ev) => emit('hoverMove', ev)"
          @hover-end="emit('hoverEnd')"
        />
      </div>

      <div
        v-else
        class="h-48 rounded-lg border border-white/15 flex items-center justify-center text-[13px] font-semibold text-slate-300"
        style="background: rgba(18, 25, 42, 0.6)"
      >
        No hay artículos en esta categoría todavía.
      </div>
    </div>

    <!-- Barra de paginación (evita lag de scroll en Ultralight CPU) -->
    <div
      v-if="totalPages > 1"
      class="shrink-0 pt-2.5 flex items-center justify-between border-t border-white/10 mt-2"
    >
      <span class="text-[11px] font-semibold text-slate-300 tabular-nums">
        {{ totalItems }} artículos · Página {{ page }} de {{ totalPages }}
      </span>

      <div class="flex items-center gap-1">
        <button
          type="button"
          :disabled="page <= 1"
          class="h-7 px-2.5 rounded border border-[#3a558c]/85 bg-[#152244] hover:border-[#c7a14a] text-[11px] font-bold text-slate-200 flex items-center gap-1 disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer"
          @click="goTo(page - 1)"
        >
          <ChevronLeft :size="13" :stroke-width="2.4" />
          <span>Anterior</span>
        </button>

        <button
          v-if="visiblePages[0] > 1"
          type="button"
          class="h-7 min-w-7 px-1.5 rounded border border-[#3a558c]/70 bg-[#152244] hover:border-[#c7a14a] text-[11px] font-bold text-slate-200 cursor-pointer tabular-nums"
          @click="goTo(1)"
        >
          1
        </button>
        <span v-if="visiblePages[0] > 2" class="px-1 text-[11px] text-slate-400">...</span>

        <button
          v-for="p in visiblePages"
          :key="p"
          type="button"
          class="h-7 min-w-7 px-1.5 rounded border text-[11px] font-bold cursor-pointer tabular-nums"
          :class="
            p === page
              ? 'border-[#ffe45e] bg-[#222f86] text-[#ffe45e]'
              : 'border-[#3a558c]/70 bg-[#152244] hover:border-[#c7a14a] text-slate-200'
          "
          @click="goTo(p)"
        >
          {{ p }}
        </button>

        <span
          v-if="visiblePages[visiblePages.length - 1] < totalPages - 1"
          class="px-1 text-[11px] text-slate-400"
        >
          ...
        </span>
        <button
          v-if="visiblePages[visiblePages.length - 1] < totalPages"
          type="button"
          class="h-7 min-w-7 px-1.5 rounded border border-[#3a558c]/70 bg-[#152244] hover:border-[#c7a14a] text-[11px] font-bold text-slate-200 cursor-pointer tabular-nums"
          @click="goTo(totalPages)"
        >
          {{ totalPages }}
        </button>

        <button
          type="button"
          :disabled="page >= totalPages"
          class="h-7 px-2.5 rounded border border-[#3a558c]/85 bg-[#152244] hover:border-[#c7a14a] text-[11px] font-bold text-slate-200 flex items-center gap-1 disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer"
          @click="goTo(page + 1)"
        >
          <span>Siguiente</span>
          <ChevronRight :size="13" :stroke-width="2.4" />
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.shop-scroll-area {
  scrollbar-width: none;
  -ms-overflow-style: none;
}

.shop-scroll-area::-webkit-scrollbar {
  display: none;
}
</style>
