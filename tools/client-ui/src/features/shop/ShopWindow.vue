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
import ShopGiftTargetModal from './ShopGiftTargetModal.vue'
import ShopBuyConfirmModal from './ShopBuyConfirmModal.vue'
import ShopHistoryView from './ShopHistoryView.vue'
import ShopLimitedView from './ShopLimitedView.vue'
import ShopNoticeModal, { type NoticeVariant } from './ShopNoticeModal.vue'
import scBannerIcon from '../../assets/icons/sc-banner.png'
import type {
  CurrencyType,
  ResolvedShopItem,
  ShopBuyResultPayload,
  ShopCatalogItem,
  ShopCatalogPayload,
  ShopCategory,
  ShopGiftRecipient,
  ShopHistoryEntry,
  ShopHistoryPayload,
  ShopLimitedItem,
  ShopLimitedItemsPayload,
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
const giftTargetStep = ref<{
  item: ResolvedShopItem
  currency: CurrencyType
  loading: boolean
  errorMessage?: string
  errorHighlight?: string
} | null>(null)
const pendingPurchase = ref<{
  item: ResolvedShopItem
  currency: CurrencyType
  recipient?: ShopGiftRecipient | null
} | null>(null)
const noticeModal = ref<{ title: string; message: string; variant: NoticeVariant; highlight?: string } | null>(null)
const historyOpen = ref(false)
const historyLoading = ref(false)
const historyEntries = ref<ShopHistoryEntry[]>([])
const limitedOpen = ref(false)
const limitedLoading = ref(false)
const limitedItems = ref<ShopLimitedItem[]>([])

function showNotice(title: string, message: string, variant: NoticeVariant = 'info', highlight?: string) {
  tooltip.value = null
  noticeModal.value = { title, message, variant, highlight }
}

const categoryNameMap = computed(() => {
  const map = new Map<number, string>()
  for (const c of categories.value) {
    map.set(c.id, c.name)
  }
  return map
})

function matchesSubTab(item: ShopCatalogItem, tab: ShopSubTab): boolean {
  if (tab === 'Todos') return true
  if (tab === 'Ofertas') {
    return (
      item.discountPct > 0 ||
      item.originalPriceXelionCoins > item.priceXelionCoins ||
      item.originalPriceSlimeCoins > item.priceSlimeCoins ||
      item.tags.includes('Ofertas')
    )
  }
  if (tab === 'Nuevo') {
    return item.isNew || item.tags.includes('Nuevo')
  }
  if (tab === 'Limitado') {
    return item.stock >= 0 || item.maxPerAccount > 0 || item.tags.includes('Limitado')
  }
  if (tab === 'SlimeCoins') {
    return item.priceSlimeCoins > 0
  }
  if (tab === 'Popular') {
    return (item.salesCount ?? 0) > 0 || item.tags.includes('Popular')
  }
  return item.tags.includes(tab)
}

const filteredItems = computed<ShopCatalogItem[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const list = catalogItems.value.filter((item) => {
    const matchCat = activeCategoryId.value === 0 || item.categoryId === activeCategoryId.value
    if (!matchCat || !matchesSubTab(item, activeTab.value)) return false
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
  if (activeTab.value === 'Popular') {
    return [...list].sort((a, b) => (b.salesCount ?? 0) - (a.salesCount ?? 0)).slice(0, 10)
  }
  return list
})

const totalPages = computed(() => Math.max(1, Math.ceil(filteredItems.value.length / PAGE_SIZE)))

watch([activeCategoryId, activeTab, sortBy, searchQuery, catalogItems], () => {
  currentPage.value = 1
  tooltip.value = null
})

watch([activeCategoryId, searchQuery], () => {
  if (historyOpen.value) historyOpen.value = false
  if (limitedOpen.value) limitedOpen.value = false
})

// Top 3 más vendidos dentro de la categoría activa (visible en todas las pestañas)
const topPopularRankMap = computed<Map<number, number>>(() => {
  const map = new Map<number, number>()
  const inCat = catalogItems.value.filter(
    (it) =>
      (activeCategoryId.value === 0 || it.categoryId === activeCategoryId.value) &&
      (it.salesCount ?? 0) > 0,
  )
  inCat.sort((a, b) => (b.salesCount ?? 0) - (a.salesCount ?? 0))
  for (let i = 0; i < Math.min(3, inCat.length); i++) {
    map.set(inCat[i].id, i + 1)
  }
  return map
})

// Resolver metadatos SHN/íconos solo para la página visible (máximo 18 items)
const visibleItems = computed<ResolvedShopItem[]>(() => {
  const start = (currentPage.value - 1) * PAGE_SIZE
  const slice = filteredItems.value.slice(start, start + PAGE_SIZE)
  const rankMap = topPopularRankMap.value
  return slice.map((entry) => {
    const asset = getGameItemByInx(entry.itemInx)
    return {
      ...entry,
      categoryName: categoryNameMap.value.get(entry.categoryId) ?? '',
      asset,
      displayName: asset?.name || entry.itemInx,
      popularRank: rankMap.get(entry.id) ?? 0,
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
  limitedOpen.value = false
  historyOpen.value = false
  noticeModal.value = null
  pendingPurchase.value = null
  giftTargetStep.value = null
  tooltip.value = null
  xelion.setKeyboardFocus(false)
  xelion.send('shop:close', {})
  windowStore.close('shop')
}

function onKeyDown(ev: KeyboardEvent) {
  if (ev.key === 'Escape') {
    ev.preventDefault()
    if (noticeModal.value) {
      noticeModal.value = null
      return
    }
    if (historyOpen.value) {
      historyOpen.value = false
      return
    }
    if (limitedOpen.value) {
      limitedOpen.value = false
      return
    }
    if (pendingPurchase.value) {
      pendingPurchase.value = null
      return
    }
    if (giftTargetStep.value) {
      giftTargetStep.value = null
      return
    }
    handleBack()
  }
}

function handleBuy(item: ResolvedShopItem, currency: CurrencyType) {
  tooltip.value = null
  if (shopMode.value === 'gift') {
    giftTargetStep.value = { item, currency, loading: false }
    return
  }
  pendingPurchase.value = { item, currency, recipient: null }
}

function handleGiftTargetSubmit(charName: string) {
  if (!giftTargetStep.value) return
  giftTargetStep.value = {
    ...giftTargetStep.value,
    loading: true,
    errorMessage: undefined,
    errorHighlight: undefined,
  }
  xelion.send('shop:lookupChar', { charName })
}

function confirmPurchase(targetCharName: string) {
  if (!pendingPurchase.value) return
  const { item, currency } = pendingPurchase.value
  pendingPurchase.value = null
  xelion.send('shop:buy', {
    shopItemId: item.id,
    currency,
    mode: shopMode.value,
    targetCharName,
  })
}

function handleTopUp() {
  xelion.send('shop:topUp', {})
  showNotice('Recarga de monedas', 'Recarga de Xelion Coins disponible próximamente.', 'info')
}

function handleOpenHistory() {
  tooltip.value = null
  limitedOpen.value = false
  if (historyOpen.value) {
    historyOpen.value = false
    return
  }
  historyOpen.value = true
  historyLoading.value = true
  xelion.send('shop:requestHistory', {})
}

function handleOpenRewards() {
  tooltip.value = null
  historyOpen.value = false
  if (limitedOpen.value) {
    limitedOpen.value = false
    return
  }
  limitedOpen.value = true
  limitedLoading.value = true
  xelion.send('shop:requestLimited', {})
}

let offCatalog: (() => void) | null = null
let offBuyResult: (() => void) | null = null
let offCharLookup: (() => void) | null = null
let offHistory: (() => void) | null = null
let offLimited: (() => void) | null = null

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
    if (res.message) {
      showNotice(
        res.ok ? 'Compra realizada' : 'No se pudo completar',
        res.message,
        res.ok ? 'success' : 'error',
        res.highlight,
      )
    }
  })

  offCharLookup = xelion.on<ShopGiftRecipient>('shop:charLookupResult', (res) => {
    if (!giftTargetStep.value) return
    if (res && res.found) {
      const { item, currency } = giftTargetStep.value
      giftTargetStep.value = null
      pendingPurchase.value = { item, currency, recipient: res }
      return
    }
    giftTargetStep.value = {
      ...giftTargetStep.value,
      loading: false,
      errorMessage: res?.message || 'No encontramos ese personaje. Revisá el nombre e intentá nuevamente.',
      errorHighlight: res?.highlight,
    }
  })

  offHistory = xelion.on<ShopHistoryPayload>('shop:history', (data) => {
    historyLoading.value = false
    historyEntries.value = Array.isArray(data?.entries) ? data.entries : []
  })

  offLimited = xelion.on<ShopLimitedItemsPayload>('shop:limitedItems', (data) => {
    limitedLoading.value = false
    limitedItems.value = Array.isArray(data?.items) ? data.items : []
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
  offCharLookup?.()
  offHistory?.()
  offLimited?.()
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
      :limited-active="limitedOpen"
      @back="handleBack"
      @open-rewards="handleOpenRewards"
    />

    <main class="relative flex-1 min-w-0 h-full flex flex-col overflow-hidden">
      <ShopTopBar
        v-model:sort-by="sortBy"
        v-model:mode="shopMode"
        :xelion-coins="xelionCoins"
        :slime-coins="slimeCoins"
        :history-active="historyOpen"
        @top-up="handleTopUp"
        @open-history="handleOpenHistory"
      />

      <ShopHistoryView
        v-if="historyOpen"
        :entries="historyEntries"
        :loading="historyLoading"
        @close="historyOpen = false"
      />

      <ShopLimitedView
        v-else-if="limitedOpen"
        :items="limitedItems"
        :loading="limitedLoading"
        @close="limitedOpen = false"
      />

      <template v-else>
        <CategoryTabs v-model:active-tab="activeTab" />

        <!-- Banner promocional SlimeCoins -->
        <div
          v-if="activeTab === 'SlimeCoins'"
          class="mx-6 mb-3.5 px-5 py-3 rounded-lg border border-purple-400/45 flex items-center justify-between gap-5 overflow-hidden shrink-0"
          style="background: linear-gradient(90deg, rgba(64, 24, 108, 0.92) 0%, rgba(32, 26, 78, 0.90) 55%, rgba(18, 30, 66, 0.90) 100%)"
        >
          <div class="flex items-center gap-4 min-w-0">
            <img
              :src="scBannerIcon"
              alt="Slime Coins"
              class="w-20 h-20 shrink-0 object-contain pointer-events-none"
              draggable="false"
            />
            <div class="min-w-0">
              <div class="mb-0.5 text-[10px] font-bold uppercase tracking-wider text-[#ffe45e]">
                Exclusivo · Slime Coins
              </div>
              <h3 class="text-[16px] font-extrabold text-white leading-tight [text-shadow:0_1px_2px_rgba(0,0,0,0.8)]">
                ¡Canjeá tus Slime Coins por recompensas únicas!
              </h3>
              <p class="mt-1 text-[12px] text-purple-100/85 leading-snug max-w-[540px]">
                Obtené Slime Coins participando en eventos, misiones especiales y recompensas de actividad dentro de Xelion.
              </p>
            </div>
          </div>

          <div class="shrink-0 text-right hidden sm:block">
            <div class="text-[10px] font-bold uppercase tracking-wider text-purple-200/75">Tu saldo actual</div>
            <div class="text-[20px] font-black text-purple-300 tabular-nums leading-tight [text-shadow:0_1px_3px_rgba(0,0,0,0.85)]">
              {{ slimeCoins.toString().replace(/\B(?=(\d{3})+(?!\d))/g, '.') }} SC
            </div>
          </div>
        </div>

        <ShopGrid
          v-model:page="currentPage"
          :items="visibleItems"
          :mode="shopMode"
          :prefer-slime-coins="activeTab === 'SlimeCoins'"
          :total-pages="totalPages"
          :total-items="filteredItems.length"
          @buy="handleBuy"
          @hover-start="onHoverStart"
          @hover-move="onHoverMove"
          @hover-end="onHoverEnd"
        />
      </template>

      <ShopNoticeModal
        v-if="noticeModal"
        :title="noticeModal.title"
        :message="noticeModal.message"
        :variant="noticeModal.variant"
        :highlight="noticeModal.highlight"
        @close="noticeModal = null"
      />

      <ShopGiftTargetModal
        v-if="giftTargetStep"
        :item="giftTargetStep.item"
        :loading="giftTargetStep.loading"
        :error-message="giftTargetStep.errorMessage"
        :error-highlight="giftTargetStep.errorHighlight"
        @submit="handleGiftTargetSubmit"
        @cancel="giftTargetStep = null"
      />

      <ShopBuyConfirmModal
        v-if="pendingPurchase"
        :item="pendingPurchase.item"
        :currency="pendingPurchase.currency"
        :mode="shopMode"
        :xelion-coins="xelionCoins"
        :slime-coins="slimeCoins"
        :recipient="pendingPurchase.recipient"
        @confirm="confirmPurchase"
        @cancel="pendingPurchase = null"
      />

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
