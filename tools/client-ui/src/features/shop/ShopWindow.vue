<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useWindowStore } from '../../core/windows/windowStore'
import { WINDOW_REGISTRY } from '../../core/windows/windowRegistry'
import { xelion } from '../../core/bridge/xelion'
import { getGameItemByInx, type GameItemAsset } from '../../shared/gameAssets'
import GameItemTooltip from '../../shared/components/GameItemTooltip.vue'
import ShopSidebar from './ShopSidebar.vue'
import ShopTopBar from './ShopTopBar.vue'
import CategoryTabs from './CategoryTabs.vue'
import ShopGrid from './ShopGrid.vue'
import {
  MOCK_SHOP_CATALOG,
  type CurrencyType,
  type ResolvedShopItem,
  type ShopMode,
  type ShopSubTab,
  type SidebarCategory,
  type SortOption,
} from './types'

const windowStore = useWindowStore()

const activeCategory = ref<SidebarCategory>('Destacados')
const activeTab = ref<ShopSubTab>('Todos')
const shopMode = ref<ShopMode>('buy')
const sortBy = ref<SortOption>('default')

const xcBalance = ref(5400)
const goldBalance = ref(4500)
const couponBalance = ref(0)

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
  }, 2400)
}

const resolvedCatalog = computed<ResolvedShopItem[]>(() =>
  MOCK_SHOP_CATALOG.map((entry) => {
    const asset = getGameItemByInx(entry.itemInx)
    return {
      ...entry,
      asset,
      displayName: asset?.name || entry.itemInx,
    }
  }),
)

const visibleItems = computed<ResolvedShopItem[]>(() => {
  const list = resolvedCatalog.value.filter((item) => {
    const matchCat =
      activeCategory.value === 'Destacados' ? true : item.category === activeCategory.value
    const matchTab = activeTab.value === 'Todos' || item.tags.includes(activeTab.value)
    return matchCat && matchTab
  })

  if (sortBy.value === 'price_asc') {
    return [...list].sort((a, b) => a.xcPrice - b.xcPrice)
  }
  if (sortBy.value === 'price_desc') {
    return [...list].sort((a, b) => b.xcPrice - a.xcPrice)
  }
  if (sortBy.value === 'discount') {
    return [...list].sort((a, b) => (b.discountPercent ?? 0) - (a.discountPercent ?? 0))
  }
  return list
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
  xelion.send('shop:close', {})
  windowStore.close('shop')
}

function handleBuy(item: ResolvedShopItem, currency: CurrencyType) {
  xelion.send('shop:buy', {
    itemId: item.id,
    itemInx: item.itemInx,
    quantity: item.quantity,
    currency,
    mode: shopMode.value,
  })
  const verb = shopMode.value === 'gift' ? 'Regalo enviado' : 'Compra solicitada'
  const priceText = currency === 'xc' ? `${item.xcPrice} XC` : `${item.goldPrice ?? 0} Oro`
  showToast(`${verb}: ${item.displayName} (${priceText})`)
}

function handleTopUp() {
  xelion.send('shop:topUp', {})
  showToast('Abriendo recarga de Xelion Coins...')
}

function handleOpenRewards() {
  tooltip.value = null
  windowStore.close('shop')
  const meta = WINDOW_REGISTRY.attendance
  windowStore.open(meta.id, meta.title, meta.defaultWidth)
}

let offBuyResult: (() => void) | null = null

onMounted(() => {
  offBuyResult = xelion.on<{ message?: string }>('shop:buyResult', (res) => {
    if (res?.message) showToast(res.message)
  })
})

onUnmounted(() => {
  tooltip.value = null
  offBuyResult?.()
  if (toastTimer) clearTimeout(toastTimer)
})
</script>

<template>
  <!-- Fondo atmósfera tipo Genshin Impact / Paimon's Bargains (semitransparente sobre el juego 3D, sin blur) -->
  <div
    class="fixed inset-0 w-screen h-screen overflow-hidden select-none flex pointer-events-auto"
    style="
      background:
        radial-gradient(circle at 68% 42%, rgba(72, 128, 214, 0.34) 0%, transparent 50%),
        radial-gradient(circle at 28% 85%, rgba(56, 108, 192, 0.28) 0%, transparent 50%),
        linear-gradient(135deg, rgba(16, 30, 62, 0.80) 0%, rgba(24, 46, 92, 0.74) 48%, rgba(12, 24, 52, 0.84) 100%);
    "
  >
    <!-- Sidebar izquierdo -->
    <ShopSidebar
      v-model:active-category="activeCategory"
      @back="handleBack"
      @open-rewards="handleOpenRewards"
    />

    <!-- Área principal derecha -->
    <main class="relative flex-1 min-w-0 h-full flex flex-col overflow-hidden">
      <ShopTopBar
        v-model:sort-by="sortBy"
        v-model:mode="shopMode"
        :xc-balance="xcBalance"
        :gold-balance="goldBalance"
        :coupon-balance="couponBalance"
        @top-up="handleTopUp"
      />

      <CategoryTabs v-model:active-tab="activeTab" />

      <ShopGrid
        :items="visibleItems"
        :mode="shopMode"
        @buy="handleBuy"
        @hover-start="onHoverStart"
        @hover-move="onHoverMove"
        @hover-end="onHoverEnd"
      />

      <!-- Toast de estado -->
      <div
        v-if="toastMsg"
        class="pointer-events-none absolute bottom-5 right-6 z-40 px-4 py-2 rounded-md bg-[#121a2d] border border-[#c7a14a] text-[#ffe45e] text-[12px] font-bold shadow-xl"
      >
        {{ toastMsg }}
      </div>

      <!-- Tooltip real de ítem (SHN) -->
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
