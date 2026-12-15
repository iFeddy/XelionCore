<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useWindowStore } from '../../core/windows/windowStore'
import { xelion } from '../../core/bridge/xelion'
import { getGameItemByInx, type GameItemAsset } from '../../shared/gameAssets'
import GameItemTooltip from '../../shared/components/GameItemTooltip.vue'
import ShopSidebar from './ShopSidebar.vue'
import ShopTopBar from './ShopTopBar.vue'
import CategoryTabs from './CategoryTabs.vue'
import ShopGrid from './ShopGrid.vue'
import type {
  CurrencyType,
  ResolvedShopItem,
  ShopBuyResultPayload,
  ShopCatalogItem,
  ShopCatalogPayload,
  ShopCategory,
  ShopMode,
  ShopSubTab,
  SortOption,
} from './types'

const windowStore = useWindowStore()

const categories = ref<ShopCategory[]>([])
const catalogItems = ref<ShopCatalogItem[]>([])
const activeCategoryId = ref<number>(0) // 0 = Todos
const activeTab = ref<ShopSubTab>('Todos')
const shopMode = ref<ShopMode>('buy')
const sortBy = ref<SortOption>('default')
const searchQuery = ref<string>('')
const currentPage = ref<number>(1)
const PAGE_SIZE = 18

const xelionCoins = ref(0)
const slimeCoins = ref(0)

interface ActiveTooltip {
  x: number
  y: number
  item: GameItemAsset | null
  fallbackName: string
  quantity: number
}

const tooltip = ref<ActiveTooltip | null>(null)
const toastMsg = ref<string | null>(null)
let toastTimer: ReturnType<typeof setTimeout> | null = null

function showToast(msg: string) {
  toastMsg.value = msg
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = setTimeout(() => {
    toastMsg.value = null
    toastTimer = null
  }, 2600)
}

const categoryNameMap = computed(() => {
  const map = new Map<number, string>()
  for (const c of categories.value) {
    map.set(c.id, c.name)
  }
  return map
})

const filteredItems = computed<ShopCatalogItem[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const list = catalogItems.value.filter((item) => {
    const matchCat = activeCategoryId.value === 0 || item.categoryId === activeCategoryId.value
    const matchTab = activeTab.value === 'Todos' || item.tags.includes(activeTab.value)
    if (!matchCat || !matchTab) return false
    if (!q) return true
    if (item.itemInx.toLowerCase().includes(q)) return true
    const asset = getGameItemByInx(item.itemInx)
    return Boolean(asset?.name && asset.name.toLowerCase().includes(q))
  })

  if (sortBy.value === 'price_asc') {
    return [...list].sort((a, b) => (a.priceXelionCoins || a.priceSlimeCoins) - (b.priceXelionCoins || b.priceSlimeCoins))
  }
  if (sortBy.value === 'price_desc') {
    return [...list].sort((a, b) => (b.priceXelionCoins || b.priceSlimeCoins) - (a.priceXelionCoins || a.priceSlimeCoins))
  }
  if (sortBy.value === 'discount') {
    return [...list].sort((a, b) => b.discountPct - a.discountPct)
  }
  return list
})

const totalPages = computed(() => Math.max(1, Math.ceil(filteredItems.value.length / PAGE_SIZE)))

watch([activeCategoryId, activeTab, sortBy, searchQuery, catalogItems], () => {
  currentPage.value = 1
  tooltip.value = null
})

// Resolver metadatos SHN/íconos solo para la página visible (máximo 18 items)
const visibleItems = computed<ResolvedShopItem[]>(() => {
  const start = (currentPage.value - 1) * PAGE_SIZE
  const slice = filteredItems.value.slice(start, start + PAGE_SIZE)
  return slice.map((entry) => {
    const asset = getGameItemByInx(entry.itemInx)
    return {
      ...entry,
      categoryName: categoryNameMap.value.get(entry.categoryId) ?? '',
      asset,
      displayName: asset?.name || entry.itemInx,
    }
  })
})

function onHoverStart(item: ResolvedShopItem, ev: MouseEvent) {
  tooltip.value = {
    x: ev.clientX,
    y: ev.clientY,
    item: item.asset,
    fallbackName: item.displayName,
    quantity: item.quantity,
  }
}

function onHoverMove(ev: MouseEvent) {
  if (!tooltip.value) return
  tooltip.value = { ...tooltip.value, x: ev.clientX, y: ev.clientY }
}

function onHoverEnd() {
  tooltip.value = null
}

function handleBack() {
  tooltip.value = null
  xelion.setKeyboardFocus(false)
  xelion.send('shop:close', {})
  windowStore.close('shop')
}

function onKeyDown(ev: KeyboardEvent) {
  if (ev.key === 'Escape') {
    ev.preventDefault()
    handleBack()
  }
}

function handleBuy(item: ResolvedShopItem, currency: CurrencyType) {
  xelion.send('shop:buy', {
    shopItemId: item.id,
    currency,
    mode: shopMode.value,
    targetCharName: '',
  })
}

function handleTopUp() {
  xelion.send('shop:topUp', {})
  showToast('Recarga de Xelion Coins disponible próximamente.')
}

function handleOpenRewards() {
  activeCategoryId.value = 0
  activeTab.value = 'Limitado'
  searchQuery.value = ''
  currentPage.value = 1
}

let offCatalog: (() => void) | null = null
let offBuyResult: (() => void) | null = null

onMounted(() => {
  offCatalog = xelion.on<ShopCatalogPayload>('shop:catalog', (data) => {
    if (!data) return
    xelionCoins.value = data.xelionCoins ?? 0
    slimeCoins.value = data.slimeCoins ?? 0
    categories.value = Array.isArray(data.categories) ? data.categories : []
    catalogItems.value = Array.isArray(data.items) ? data.items : []
  })

  offBuyResult = xelion.on<ShopBuyResultPayload>('shop:buyResult', (res) => {
    if (!res) return
    if (typeof res.xelionCoins === 'number') xelionCoins.value = res.xelionCoins
    if (typeof res.slimeCoins === 'number') slimeCoins.value = res.slimeCoins
    if (res.ok && typeof res.shopItemId === 'number' && typeof res.stock === 'number') {
      const target = catalogItems.value.find((it) => it.id === res.shopItemId)
      if (target) target.stock = res.stock
    }
    if (res.message) showToast(res.message)
  })

  window.addEventListener('keydown', onKeyDown)
  xelion.setKeyboardFocus(true)
  xelion.send('shop:requestCatalog', {})
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  xelion.setKeyboardFocus(false)
  tooltip.value = null
  offCatalog?.()
  offBuyResult?.()
  if (toastTimer) clearTimeout(toastTimer)
})
</script>

<template>
  <!-- Fondo azulado más opaco sobre el juego 3D -->
  <div
    class="fixed inset-0 w-screen h-screen overflow-hidden select-none flex pointer-events-auto"
    style="background: linear-gradient(135deg, rgba(14, 26, 54, 0.95) 0%, rgba(20, 38, 78, 0.93) 50%, rgba(10, 20, 44, 0.97) 100%)"
  >
    <ShopSidebar
      v-model:active-category-id="activeCategoryId"
      v-model:search-query="searchQuery"
      :categories="categories"
      @back="handleBack"
      @open-rewards="handleOpenRewards"
    />

    <main class="relative flex-1 min-w-0 h-full flex flex-col overflow-hidden">
      <ShopTopBar
        v-model:sort-by="sortBy"
        v-model:mode="shopMode"
        :xelion-coins="xelionCoins"
        :slime-coins="slimeCoins"
        @top-up="handleTopUp"
      />

      <CategoryTabs v-model:active-tab="activeTab" />

      <ShopGrid
        v-model:page="currentPage"
        :items="visibleItems"
        :mode="shopMode"
        :total-pages="totalPages"
        :total-items="filteredItems.length"
        @buy="handleBuy"
        @hover-start="onHoverStart"
        @hover-move="onHoverMove"
        @hover-end="onHoverEnd"
      />

      <div
        v-if="toastMsg"
        class="pointer-events-none absolute bottom-5 right-6 z-40 px-4 py-2 rounded-md bg-[#121a2d] border border-[#c7a14a] text-[#ffe45e] text-[12px] font-bold shadow-xl"
      >
        {{ toastMsg }}
      </div>

      <GameItemTooltip
        :visible="tooltip !== null"
        :x="tooltip?.x ?? 0"
        :y="tooltip?.y ?? 0"
        :item="tooltip?.item"
        :fallback-name="tooltip?.fallbackName"
        :quantity="tooltip?.quantity"
      />
    </main>
  </div>
</template>
