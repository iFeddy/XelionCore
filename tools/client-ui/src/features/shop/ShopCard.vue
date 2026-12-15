<script setup lang="ts">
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
</script>

<template>
  <article
    class="group relative w-full aspect-[3/3.6] rounded-lg overflow-hidden border border-[#3a558c]/85 hover:border-[#c7a14a] flex flex-col justify-between select-none transition-colors"
    style="
      background: linear-gradient(180deg, #213462 0%, #152244 55%, #0d152b 100%);
      box-shadow: 0 4px 14px rgba(8, 12, 24, 0.55), inset 0 1px 0 rgba(147, 197, 253, 0.25);
      transform: translateZ(0);
    "
    @mouseenter="emit('hoverStart', props.item, $event)"
    @mousemove="emit('hoverMove', $event)"
    @mouseleave="emit('hoverEnd')"
  >
    <!-- Header del card: Nombre + Badges -->
    <div class="relative z-10 flex items-start justify-between gap-1 px-2 pt-2">
      <div class="min-w-0">
        <div
          class="text-[11px] font-bold text-white leading-tight truncate [text-shadow:0_1px_2px_rgba(0,0,0,0.95)]"
        >
          {{ item.displayName }}
        </div>
        <span class="text-[9px] font-semibold text-slate-300/85">
          {{ item.category }}
        </span>
      </div>

      <div class="flex flex-col items-end gap-1 shrink-0">
        <span
          v-if="item.isNew"
          class="px-1.5 py-[2px] rounded bg-[#2563eb] border border-blue-200/80 text-white text-[9px] font-black italic tracking-wide leading-none"
        >
          NUEVO
        </span>
        <span
          v-if="item.discountPercent"
          class="px-1.5 py-[2px] rounded bg-[#dc2626] border border-red-200/80 text-white text-[10px] font-black leading-none"
        >
          -{{ item.discountPercent }}%
        </span>
      </div>
    </div>

    <!-- Centro: Ícono real del juego (SHN + DDS) -->
    <div class="relative flex-1 flex items-center justify-center">
      <div
        class="relative w-14 h-14 rounded-lg bg-[#0d1426]/85 border border-[#c7a14a]/55 group-hover:border-[#ffe45e] flex items-center justify-center"
        style="box-shadow: inset 0 1px 6px rgba(0, 0, 0, 0.75)"
      >
        <GameItemIcon
          :item="item.asset"
          :alt="item.displayName"
          :size="36"
          fallback-class="text-[#ffe45e]"
        />
        <span
          v-if="item.quantity > 1"
          class="absolute bottom-0.5 right-1 text-[10px] font-black text-white [text-shadow:0_1px_2px_#000]"
        >
          x{{ item.quantity }}
        </span>
      </div>
    </div>

    <!-- Footer: Precios + Botón de compra -->
    <div class="relative z-10 flex flex-col">
      <div
        class="px-2.5 pt-3 pb-2 flex items-end justify-center gap-2 border-t border-white/[0.08]"
        style="background: linear-gradient(to top, rgba(10, 15, 28, 0.92), rgba(15, 23, 42, 0.55))"
      >
        <!-- Precio XC -->
        <button
          type="button"
          class="flex items-center gap-1 px-1.5 py-0.5 rounded hover:bg-white/10 transition-colors cursor-pointer"
          :title="mode === 'gift' ? 'Regalar con Xelion Coins' : 'Comprar con Xelion Coins'"
          @click.stop="emit('buy', props.item, 'xc')"
        >
          <svg class="w-3.5 h-3.5 shrink-0" viewBox="0 0 20 20" fill="none">
            <polygon points="10,2 17,8 10,18 3,8" fill="#38bdf8" stroke="#bae6fd" stroke-width="1.2" />
            <polygon points="10,2 14,8 10,18 6,8" fill="#e0f2fe" />
          </svg>
          <span class="flex flex-col items-start leading-none">
            <span
              v-if="item.originalXcPrice"
              class="text-[9px] text-slate-400 line-through tabular-nums"
            >
              {{ item.originalXcPrice }}
            </span>
            <span class="text-[12px] font-bold text-[#bae6fd] tabular-nums">
              {{ item.xcPrice }}
            </span>
          </span>
        </button>

        <template v-if="item.goldPrice">
          <span class="text-[11px] font-bold text-slate-500 pb-0.5">/</span>
          <button
            type="button"
            class="flex items-center gap-1 px-1.5 py-0.5 rounded hover:bg-white/10 transition-colors cursor-pointer"
            :title="mode === 'gift' ? 'Regalar con Oro' : 'Comprar con Oro'"
            @click.stop="emit('buy', props.item, 'gold')"
          >
            <svg class="w-3.5 h-3.5 shrink-0" viewBox="0 0 20 20" fill="none">
              <circle cx="10" cy="10" r="8.5" fill="#f59e0b" stroke="#b45309" stroke-width="1.3" />
              <circle cx="10" cy="10" r="5.5" fill="#fde047" />
            </svg>
            <span class="text-[12px] font-bold text-[#fde047] tabular-nums">
              {{ item.goldPrice }}
            </span>
          </button>
        </template>
      </div>

      <!-- Botón de acción inferior (estilo barra azul/dorada Xelion) -->
      <button
        type="button"
        class="h-7 w-full flex items-center justify-center text-[11px] font-bold tracking-wide text-[#ffe45e] hover:brightness-115 border-t border-[#c7a14a]/60 transition cursor-pointer [text-shadow:0_1px_1px_rgba(0,0,0,0.9)]"
        style="background: linear-gradient(180deg, #222f86 0%, #113f84 100%)"
        @click.stop="emit('buy', props.item, 'xc')"
      >
        {{ mode === 'gift' ? 'Regalar' : 'Comprar' }}
      </button>
    </div>
  </article>
</template>
