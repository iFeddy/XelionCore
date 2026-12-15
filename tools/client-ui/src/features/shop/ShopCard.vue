<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Gift, ShoppingCart } from 'lucide-vue-next'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import type { CurrencyType, ResolvedShopItem, ShopMode } from './types'

const props = defineProps<{
  item: ResolvedShopItem
  mode: ShopMode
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
const defaultCurrency = computed<CurrencyType>(() => (hasXC.value ? 'XelionCoins' : 'SlimeCoins'))
const outOfStock = computed(() => props.item.stock === 0)
</script>

<template>
  <article
    class="group relative w-full rounded-lg overflow-hidden border border-[#3a558c]/85 hover:border-[#c7a14a] flex flex-col justify-between select-none"
    :class="outOfStock ? 'opacity-60' : ''"
    style="background: linear-gradient(180deg, #213462 0%, #152244 55%, #0d152b 100%)"
    @mouseenter="emit('hoverStart', props.item, $event)"
    @mousemove="emit('hoverMove', $event)"
    @mouseleave="emit('hoverEnd')"
  >
    <!-- Header del card: Nombre + Badges -->
    <div class="relative z-10 flex items-start justify-between gap-1 px-2 pt-2">
      <div class="min-w-0 flex-1">
        <div
          class="text-[11px] font-bold text-white leading-tight truncate [text-shadow:0_1px_2px_rgba(0,0,0,0.95)]"
        >
          {{ item.displayName }}
        </div>
        <div
          v-if="item.categoryName"
          class="text-[9px] font-semibold text-[#ffe45e]/85 leading-tight truncate [text-shadow:0_1px_1px_#000]"
        >
          {{ item.categoryName }}
        </div>
      </div>

      <div class="flex flex-col items-end gap-1 shrink-0">
        <span
          v-if="item.isNew"
          class="px-1.5 py-[2px] rounded bg-[#2563eb] border border-blue-200/80 text-white text-[9px] font-black italic tracking-wide leading-none"
        >
          NUEVO
        </span>
        <span
          v-if="item.discountPct > 0"
          class="px-1.5 py-[2px] rounded bg-[#dc2626] border border-red-200/80 text-white text-[10px] font-black leading-none"
        >
          -{{ item.discountPct }}%
        </span>
      </div>
    </div>

    <!-- Centro: imagen 80x80 nativa centrada sin marco (o fallback al ícono del SHN) -->
    <div class="relative flex-1 flex items-center justify-center py-1">
      <div class="relative w-20 h-20 flex items-center justify-center">
        <img
          v-if="resolvedImageSrc && !imgFailed"
          :src="resolvedImageSrc"
          :alt="item.displayName"
          class="w-20 h-20 object-contain rounded pointer-events-none"
          draggable="false"
          @error="imgFailed = true"
        />
        <GameItemIcon
          v-else
          :item="item.asset"
          :alt="item.displayName"
          :size="40"
          fallback-class="text-[#ffe45e]"
        />
        <span
          v-if="item.quantity > 1"
          class="absolute bottom-0 right-0 px-1 rounded bg-black/75 text-[10px] font-black text-white [text-shadow:0_1px_2px_#000]"
        >
          x{{ item.quantity }}
        </span>
      </div>
    </div>

    <!-- Footer: Precios en XelionCoins / SlimeCoins + Botón -->
    <div
      class="relative z-10 mt-auto flex flex-col items-center gap-1.5 px-2 pt-1.5 pb-2 border-t border-white/[0.08]"
      style="background: linear-gradient(to top, rgba(10, 15, 28, 0.94), rgba(15, 23, 42, 0.55))"
    >
      <div class="flex items-end justify-center gap-1.5">
        <button
          v-if="hasXC"
          type="button"
          :disabled="outOfStock"
          class="flex items-center gap-1 px-1.5 py-0.5 rounded hover:bg-white/10 transition-colors cursor-pointer disabled:cursor-not-allowed"
          title="Xelion Coins"
          @click.stop="emit('buy', props.item, 'XelionCoins')"
        >
          <svg class="w-3.5 h-3.5 shrink-0" viewBox="0 0 20 20" fill="none">
            <polygon points="10,2 17,8 10,18 3,8" fill="#38bdf8" stroke="#bae6fd" stroke-width="1.2" />
            <polygon points="10,2 14,8 10,18 6,8" fill="#e0f2fe" />
          </svg>
          <span class="flex flex-col items-start leading-none">
            <span
              v-if="item.originalPriceXelionCoins > item.priceXelionCoins"
              class="text-[9px] text-slate-400 line-through tabular-nums"
            >
              {{ item.originalPriceXelionCoins }}
            </span>
            <span class="text-[11px] font-bold text-[#bae6fd] tabular-nums">
              {{ item.priceXelionCoins }}
            </span>
          </span>
        </button>

        <span v-if="hasXC && hasSC" class="text-[11px] font-bold text-slate-500 pb-0.5">/</span>

        <button
          v-if="hasSC"
          type="button"
          :disabled="outOfStock"
          class="flex items-center gap-1 px-1.5 py-0.5 rounded hover:bg-white/10 transition-colors cursor-pointer disabled:cursor-not-allowed"
          title="Slime Coins"
          @click.stop="emit('buy', props.item, 'SlimeCoins')"
        >
          <svg class="w-3.5 h-3.5 shrink-0" viewBox="0 0 20 20" fill="none">
            <circle cx="10" cy="10" r="8.5" fill="#10b981" stroke="#6ee7b7" stroke-width="1.2" />
            <circle cx="7.6" cy="9" r="1.2" fill="#064e3b" />
            <circle cx="12.4" cy="9" r="1.2" fill="#064e3b" />
          </svg>
          <span class="flex flex-col items-start leading-none">
            <span
              v-if="item.originalPriceSlimeCoins > item.priceSlimeCoins"
              class="text-[9px] text-slate-400 line-through tabular-nums"
            >
              {{ item.originalPriceSlimeCoins }}
            </span>
            <span class="text-[11px] font-bold text-emerald-300 tabular-nums">
              {{ item.priceSlimeCoins }}
            </span>
          </span>
        </button>
      </div>

      <button
        type="button"
        :disabled="outOfStock"
        class="h-6 px-4 rounded border border-[#ffe45e] bg-gradient-to-b from-[#ffe45e] to-[#c7a14a] hover:from-[#fff2a6] hover:to-[#e0b85c] hover:border-white active:from-[#e0b85c] active:to-[#a88232] flex items-center justify-center gap-1 text-[11px] font-extrabold tracking-wide text-[#0e1936] cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
        @click.stop="emit('buy', props.item, defaultCurrency)"
      >
        <Gift v-if="!outOfStock && mode === 'gift'" :size="12" :stroke-width="2.4" />
        <ShoppingCart v-else-if="!outOfStock" :size="12" :stroke-width="2.4" />
        <span>{{ outOfStock ? 'Agotado' : mode === 'gift' ? 'Regalar' : 'Comprar' }}</span>
      </button>
    </div>
  </article>
</template>
