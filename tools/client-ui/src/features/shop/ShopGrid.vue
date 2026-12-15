<script setup lang="ts">
import ShopCard from './ShopCard.vue'
import type { CurrencyType, ResolvedShopItem, ShopMode } from './types'

defineProps<{
  items: ResolvedShopItem[]
  mode: ShopMode
}>()

const emit = defineEmits<{
  buy: [item: ResolvedShopItem, currency: CurrencyType]
  hoverStart: [item: ResolvedShopItem, ev: MouseEvent]
  hoverMove: [ev: MouseEvent]
  hoverEnd: []
}>()
</script>

<template>
  <div class="shop-scroll-area flex-1 min-h-0 overflow-y-auto px-6 pb-6">
    <div v-if="items.length > 0" class="grid grid-cols-6 gap-2.5">
      <ShopCard
        v-for="item in items"
        :key="item.id"
        :item="item"
        :mode="mode"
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
