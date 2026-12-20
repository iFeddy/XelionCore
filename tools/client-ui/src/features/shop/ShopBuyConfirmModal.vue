<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowRight, Check, Gift, ShoppingCart, UserCheck, X } from 'lucide-vue-next'
import xcIcon from '../../assets/icons/xc.png'
import scIcon from '../../assets/icons/sc.png'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import { formatCoins, type CurrencyType, type ResolvedShopItem, type ShopGiftRecipient, type ShopMode } from './types'

const props = defineProps<{
  item: ResolvedShopItem
  currency: CurrencyType
  mode: ShopMode
  xelionCoins: number
  slimeCoins: number
  recipient?: ShopGiftRecipient | null
}>()

const emit = defineEmits<{
  confirm: [targetCharName: string]
  cancel: []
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

watch(
  () => props.item.id,
  () => {
    imgFailed.value = false
  },
)

const isXC = computed(() => props.currency === 'XelionCoins')
const currencyShort = computed(() => (isXC.value ? 'XC' : 'SC'))
const price = computed(() => (isXC.value ? props.item.priceXelionCoins : props.item.priceSlimeCoins))
const currentBalance = computed(() => (isXC.value ? props.xelionCoins : props.slimeCoins))
const finalBalance = computed(() => currentBalance.value - price.value)
const insufficient = computed(() => finalBalance.value < 0)
const canConfirm = computed(
  () => !insufficient.value && (props.mode !== 'gift' || Boolean(props.recipient?.charName)),
)
</script>

<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/65 select-none"
    @click.self="emit('cancel')"
  >
    <div
      class="w-[380px] rounded-xl border border-[#c7a14a] overflow-hidden"
      style="background: linear-gradient(180deg, #1b2c57 0%, #101b38 60%, #0b1328 100%)"
    >
      <!-- Header compacto -->
      <div
        class="px-3.5 py-1.5 flex items-center justify-between border-b border-white/10"
        style="background: linear-gradient(90deg, #222f86 0%, #152b63 100%)"
      >
        <div class="flex items-center gap-1.5 text-[12px] font-bold text-slate-100">
          <Gift v-if="mode === 'gift'" :size="14" :stroke-width="2.3" class="shrink-0" />
          <ShoppingCart v-else :size="14" :stroke-width="2.3" class="shrink-0" />
          <span>{{ mode === 'gift' ? 'Confirmar regalo' : 'Confirmar compra' }}</span>
        </div>
        <button
          type="button"
          class="w-5 h-5 rounded flex items-center justify-center text-slate-300 hover:text-white hover:bg-white/10 cursor-pointer"
          @click="emit('cancel')"
        >
          <X :size="13" :stroke-width="2.4" class="shrink-0" />
        </button>
      </div>

      <!-- Body -->
      <div class="px-5 py-4 flex flex-col items-center text-center gap-3.5">
        <div class="relative w-16 h-16 flex items-center justify-center">
          <img
            v-if="resolvedImageSrc && !imgFailed"
            :src="resolvedImageSrc"
            :alt="item.displayName"
            class="w-16 h-16 object-contain rounded pointer-events-none"
            draggable="false"
            @error="imgFailed = true"
          />
          <GameItemIcon v-else :item="item.asset" :alt="item.displayName" :size="40" fallback-class="text-[#ffe45e]" />
          <span
            v-if="item.quantity > 1"
            class="absolute bottom-0 right-0 px-1 rounded bg-black/75 text-[10px] font-black text-white"
          >
            x{{ item.quantity }}
          </span>
        </div>

        <p class="text-[13px] leading-relaxed text-slate-100">
          ¿Estás seguro de {{ mode === 'gift' ? 'regalar' : 'comprar' }}
          <span class="text-[#ffe45e] font-bold">{{ item.displayName }}</span>
          por
          <span class="text-[#ffe45e] font-bold tabular-nums">{{ formatCoins(price) }} {{ currencyShort }}</span>?
        </p>

        <!-- Ficha verificada del destinatario (solo modo regalar) -->
        <div
          v-if="mode === 'gift' && recipient"
          class="w-full px-3.5 py-2 rounded-lg border border-[#c7a14a]/50 bg-[#132042]/90 flex items-center justify-center gap-2 text-[12px]"
        >
          <UserCheck :size="15" :stroke-width="2.2" class="text-emerald-400 shrink-0" />
          <span class="text-slate-300">Para:</span>
          <span class="text-[#ffe45e] font-bold">{{ recipient.charName }}</span>
          <span class="text-slate-400">·</span>
          <span class="text-slate-200 font-semibold">Nv. {{ recipient.level }}</span>
          <span class="text-slate-400">·</span>
          <span class="text-[#bae6fd] font-semibold">{{ recipient.className }}</span>
        </div>

        <!-- Saldo actual -> Saldo final -->
        <div
          class="w-full px-3.5 py-2.5 rounded-lg border border-white/10 bg-[#0b1224]/90 flex items-center justify-center gap-3"
        >
          <div class="flex items-center gap-1.5">
            <img v-if="isXC" :src="xcIcon" alt="XC" class="w-4 h-4 shrink-0 object-contain pointer-events-none" draggable="false" />
            <img v-else :src="scIcon" alt="SC" class="w-4 h-4 shrink-0 object-contain pointer-events-none" draggable="false" />
            <span class="text-[13px] font-bold tabular-nums line-through text-slate-400">
              {{ formatCoins(currentBalance) }} {{ currencyShort }}
            </span>
          </div>

          <ArrowRight :size="15" :stroke-width="2.4" class="text-slate-400 shrink-0" />

          <div class="flex items-center gap-1.5">
            <span
              class="text-[13px] font-extrabold tabular-nums"
              :class="insufficient ? 'text-red-400' : 'text-[#ffe45e]'"
            >
              {{ formatCoins(finalBalance) }} {{ currencyShort }}
            </span>
          </div>
        </div>

        <p v-if="insufficient" class="text-[11px] font-semibold text-red-400 -mt-1">
          No tenés saldo suficiente para completar esta operación.
        </p>
      </div>

      <!-- Footer: Sí / No -->
      <div class="px-5 pb-4 pt-1 flex items-center justify-center gap-3">
        <button
          type="button"
          :disabled="!canConfirm"
          class="h-8 min-w-[104px] px-5 rounded-md border border-[#ffe45e] bg-gradient-to-b from-[#ffe45e] to-[#c7a14a] hover:from-[#fff2a6] hover:to-[#e0b85c] hover:border-white active:from-[#e0b85c] active:to-[#a88232] flex items-center justify-center gap-1.5 text-[12px] font-extrabold text-[#0e1936] cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
          @click="emit('confirm', recipient?.charName ?? '')"
        >
          <Check :size="14" :stroke-width="2.8" class="shrink-0" />
          <span>Sí</span>
        </button>

        <button
          type="button"
          class="h-8 min-w-[104px] px-5 rounded-md border border-[#3a558c] bg-[#152244] hover:border-[#c7a14a] hover:text-white flex items-center justify-center gap-1.5 text-[12px] font-bold text-slate-200 cursor-pointer"
          @click="emit('cancel')"
        >
          <X :size="14" :stroke-width="2.4" class="shrink-0" />
          <span>No</span>
        </button>
      </div>
    </div>
  </div>
</template>
