<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Gift, ShoppingCart } from 'lucide-vue-next'
import xcIcon from '../../assets/icons/xc.png'
import scIcon from '../../assets/icons/sc.png'
import flameGif from '../../assets/icons/flame.png'
import newBadge from '../../assets/icons/new-badge.png'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import { formatCoins, type CurrencyType, type ResolvedShopItem, type ShopMode } from './types'

const props = defineProps<{
  item: ResolvedShopItem
  mode: ShopMode
  preferSlimeCoins?: boolean
}>()

const emit = defineEmits<{
  buy: [item: ResolvedShopItem, currency: CurrencyType]
  hoverStart: [item: ResolvedShopItem, ev: MouseEvent]
  hoverMove: [ev: MouseEvent]
  hoverEnd: []
}>()

const imgFailed = ref(false)
const resolvedImageSrc = computed(() => {
  const p = props.item.imagePath?.trim()
  if (!p) return ''
  if (p.startsWith('http://') || p.startsWith('https://') || p.startsWith('file:///') || p.startsWith('data:')) {
    return p
  }
  return `file:///${p.replace(/^\/+/, '')}`
})

watch(resolvedImageSrc, () => {
  imgFailed.value = false
})

const hasXC = computed(() => props.item.priceXelionCoins > 0)
const hasSC = computed(() => props.item.priceSlimeCoins > 0)
const defaultCurrency = computed<CurrencyType>(() => {
  if (props.preferSlimeCoins && hasSC.value) return 'SlimeCoins'
  return hasXC.value ? 'XelionCoins' : 'SlimeCoins'
})
const outOfStock = computed(() => props.item.stock === 0)
const topRank = computed(() => {
  const r = props.item.popularRank ?? 0
  return r >= 1 && r <= 3 ? r : 0
})
</script>

<template>
  <article
    class="group relative w-full rounded-lg overflow-visible border border-[#3a558c]/85 hover:border-[#c7a14a] flex flex-col justify-between select-none"
    :class="outOfStock ? 'opacity-60' : ''"
    style="background: linear-gradient(180deg, #213462 0%, #152244 55%, #0d152b 100%)"
    @mouseenter="emit('hoverStart', props.item, $event)" @mousemove="emit('hoverMove', $event)"
    @mouseleave="emit('hoverEnd')">
    <div
      v-if="item.isNew || item.discountPct > 0"
      class="pointer-events-none absolute -top-2 -right-2 z-20 h-10 flex items-center gap-1"
    >
      <img v-if="item.isNew" :src="newBadge" alt="Nuevo"
        class="size-10 object-contain" draggable="false" />
      <span v-if="item.discountPct > 0"
        class="size-[26px] rounded-full flex items-center justify-center bg-gradient-to-b from-[#ffe45e] to-[#c7a14a] text-[#0e1936] text-[8px] font-black leading-none">
        -{{ item.discountPct }}%
      </span>
    </div>
    <!-- Header del card: Nombre -->
    <div
      class="relative z-10 flex items-start justify-between gap-1 px-2 pt-2"
      :class="item.isNew || item.discountPct > 0 ? 'pr-8' : ''"
    >
      <div class="min-w-0 flex-1">
        <div class="text-[11px] font-bold text-white leading-tight truncate [text-shadow:0_1px_2px_rgba(0,0,0,0.95)]">
          {{ item.displayName }}
        </div>
        <div v-if="item.categoryName"
          class="text-[9px] font-semibold text-[#ffe45e]/85 leading-tight truncate [text-shadow:0_1px_1px_#000]">
          {{ item.categoryName }}
        </div>
      </div>
    </div>

    <!-- Centro: imagen 80x80 nativa centrada sin marco (o fallback al ícono del SHN) -->
    <div class="relative z-20 flex-1 flex items-center justify-center py-1">
      <div class="relative w-20 h-20 flex items-center justify-center">
        <img v-if="resolvedImageSrc && !imgFailed" :src="resolvedImageSrc" :alt="item.displayName"
          class="w-20 h-20 object-contain rounded pointer-events-none" draggable="false" @error="imgFailed = true" />
        <GameItemIcon v-else :item="item.asset" :alt="item.displayName" :size="40" fallback-class="text-[#ffe45e]" />
        <img v-if="topRank > 0" :src="flameGif" alt=""
          class="pointer-events-none absolute -bottom-2 -right-3 z-10 size-8" draggable="false" />
        <span v-if="item.quantity > 1"
          class="absolute bottom-0 right-0 px-1 rounded bg-black/75 text-[10px] font-black text-white [text-shadow:0_1px_2px_#000]">
          x{{ item.quantity }}
        </span>
      </div>
    </div>

    <!-- Footer: Precios en XelionCoins / SlimeCoins + Botón -->
    <div class="relative z-10 mt-auto rounded-b-lg flex flex-col items-center gap-1.5 px-2 pt-1.5 pb-2 border-t border-white/[0.08]"
      style="background: linear-gradient(to top, rgba(10, 15, 28, 0.94), rgba(15, 23, 42, 0.55))">
      <div class="flex items-end justify-center gap-1.5">
        <button v-if="hasXC" type="button" :disabled="outOfStock"
          class="flex items-center gap-1 px-1.5 py-0.5 rounded hover:bg-white/10 transition-colors cursor-pointer disabled:cursor-not-allowed"
          title="Xelion Coins" @click.stop="emit('buy', props.item, 'XelionCoins')">
          <img :src="xcIcon" alt="XC" class="w-3.5 h-3.5 shrink-0 object-contain pointer-events-none"
            draggable="false" />
          <span class="flex flex-col items-start leading-none">
            <span v-if="item.originalPriceXelionCoins > item.priceXelionCoins"
              class="text-[9px] text-slate-400 line-through tabular-nums">
              {{ formatCoins(item.originalPriceXelionCoins) }}
            </span>
            <span class="text-[11px] font-bold text-[#ffe45e] tabular-nums">
              {{ formatCoins(item.priceXelionCoins) }}
            </span>
          </span>
        </button>

        <span v-if="hasXC && hasSC" class="text-[11px] font-bold text-slate-500 pb-0.5">/</span>

        <button v-if="hasSC" type="button" :disabled="outOfStock"
          class="flex items-center gap-1 px-1.5 py-0.5 rounded hover:bg-white/10 transition-colors cursor-pointer disabled:cursor-not-allowed"
          title="Slime Coins" @click.stop="emit('buy', props.item, 'SlimeCoins')">
          <img :src="scIcon" alt="SC" class="w-3.5 h-3.5 shrink-0 object-contain pointer-events-none"
            draggable="false" />
          <span class="flex flex-col items-start leading-none">
            <span v-if="item.originalPriceSlimeCoins > item.priceSlimeCoins"
              class="text-[9px] text-slate-400 line-through tabular-nums">
              {{ formatCoins(item.originalPriceSlimeCoins) }}
            </span>
            <span class="text-[11px] font-bold text-purple-300 tabular-nums">
              {{ formatCoins(item.priceSlimeCoins) }}
            </span>
          </span>
        </button>
      </div>

      <button type="button" :disabled="outOfStock"
        class="h-6 px-4 rounded border border-[#ffe45e] bg-gradient-to-b from-[#ffe45e] to-[#c7a14a] hover:from-[#fff2a6] hover:to-[#e0b85c] hover:border-white active:from-[#e0b85c] active:to-[#a88232] flex items-center justify-center gap-1 text-[11px] font-extrabold tracking-wide text-[#0e1936] cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
        @click.stop="emit('buy', props.item, defaultCurrency)">
        <Gift v-if="!outOfStock && mode === 'gift'" :size="12" :stroke-width="2.4" />
        <ShoppingCart v-else-if="!outOfStock" :size="12" :stroke-width="2.4" />
        <span>{{ outOfStock ? 'Agotado' : mode === 'gift' ? 'Regalar' : 'Comprar' }}</span>
      </button>
    </div>
  </article>
</template>
