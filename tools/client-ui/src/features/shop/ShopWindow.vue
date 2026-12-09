<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { xelion } from '../../core/bridge/xelion'
import XelionButton from '../../shared/components/XelionButton.vue'
import XelionBadge from '../../shared/components/XelionBadge.vue'

interface ShopItem {
  id: number
  name: string
  category: 'Destacados' | 'Cosméticos' | 'Consumibles'
  price: number
  tag: string
}

const catalog: ShopItem[] = [
  { id: 1001, name: 'Alas de Fénix Carmesí', category: 'Cosméticos', price: 1200, tag: 'Nuevo' },
  { id: 1002, name: 'Pergamino de Encantamiento +10', category: 'Destacados', price: 450, tag: 'Popular' },
  { id: 1003, name: 'Poción de EXP x2 (1h)', category: 'Consumibles', price: 150, tag: 'Boost' },
  { id: 1004, name: 'Traje Real de Isya', category: 'Cosméticos', price: 980, tag: 'Limitado' },
]

const categories = ['Todos', 'Destacados', 'Cosméticos', 'Consumibles'] as const
const selectedCategory = ref<(typeof categories)[number]>('Todos')
const search = ref('')
const statusMsg = ref('')

const filtered = computed(() =>
  catalog.filter((item) => {
    const matchCat = selectedCategory.value === 'Todos' || item.category === selectedCategory.value
    const matchSearch = item.name.toLowerCase().includes(search.value.toLowerCase())
    return matchCat && matchSearch
  })
)

function buy(item: ShopItem) {
  xelion.send('shop:buy', { itemId: item.id, price: item.price })
}

let offBuy: (() => void) | null = null
onMounted(() => {
  offBuy = xelion.on<{ message?: string }>('shop:buyResult', (res) => {
    statusMsg.value = res?.message ?? 'Compra procesada'
  })
})
onUnmounted(() => offBuy?.())
</script>

<template>
  <div class="space-y-3 text-xs">
    <div class="flex items-center gap-2">
      <input
        v-model="search"
        type="text"
        placeholder="Buscar en Item Mall..."
        class="flex-1 px-2.5 py-1.5 rounded bg-slate-900 border border-slate-700 focus:border-amber-400 focus:outline-none text-slate-100"
      />
      <XelionBadge tone="gold">5,400 Xelion Coins</XelionBadge>
    </div>

    <div class="flex gap-1.5">
      <button
        v-for="cat in categories"
        :key="cat"
        type="button"
        class="px-2.5 py-1 rounded text-[11px] font-medium transition-colors"
        :class="
          selectedCategory === cat
            ? 'bg-amber-500/20 text-amber-300 border border-amber-400/50'
            : 'bg-slate-800/70 text-slate-400 border border-slate-700 hover:text-slate-200'
        "
        @click="selectedCategory = cat"
      >
        {{ cat }}
      </button>
    </div>

    <div class="grid grid-cols-2 gap-2.5">
      <div
        v-for="item in filtered"
        :key="item.id"
        class="p-2.5 rounded border border-slate-700/80 bg-slate-900/80 flex flex-col justify-between gap-2"
      >
        <div class="flex items-start justify-between gap-2">
          <div class="font-semibold text-slate-100">{{ item.name }}</div>
          <XelionBadge tone="blue">{{ item.tag }}</XelionBadge>
        </div>
        <div class="flex items-center justify-between pt-1 border-t border-slate-800">
          <span class="text-amber-300 font-bold">{{ item.price }} XC</span>
          <XelionButton @click="buy(item)">Comprar</XelionButton>
        </div>
      </div>
    </div>

    <div v-if="statusMsg" class="text-emerald-300 bg-emerald-950/40 border border-emerald-700/50 rounded px-2.5 py-1.5">
      {{ statusMsg }}
    </div>
  </div>
</template>
