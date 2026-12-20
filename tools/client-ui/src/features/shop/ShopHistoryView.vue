<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowLeft, ChevronLeft, ChevronRight, Gift, History, ShoppingBag } from 'lucide-vue-next'
import xcIcon from '../../assets/icons/xc.png'
import scIcon from '../../assets/icons/sc.png'
import { getGameItemByInx } from '../../shared/gameAssets'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import { formatCoins, type ShopHistoryEntry } from './types'

const props = defineProps<{
  entries: ShopHistoryEntry[]
  loading: boolean
}>()

const emit = defineEmits<{
  close: []
}>()

const PAGE_SIZE = 10
const page = ref(1)

watch(
  () => props.entries.length,
  () => {
    page.value = 1
  },
)

const totalPages = computed(() => Math.max(1, Math.ceil(props.entries.length / PAGE_SIZE)))

const visibleRows = computed(() => {
  const start = (page.value - 1) * PAGE_SIZE
  return props.entries.slice(start, start + PAGE_SIZE).map((entry) => {
    const asset = getGameItemByInx(entry.itemInx)
    const isXC = entry.currency === 'XelionCoins'
    const isGift = entry.mode === 'gift'
    return {
      ...entry,
      asset,
      displayName: asset?.name || entry.itemInx,
      isXC,
      currencyShort: isXC ? 'XC' : 'SC',
      isGift,
    }
  })
})
</script>

<template>
  <div class="flex-1 min-h-0 flex flex-col px-6 pb-4 overflow-hidden select-none">
    <!-- Cabecera de sección dentro del box principal -->
    <div
      class="mb-3 rounded-md px-3.5 py-2 flex items-center justify-between border border-white/15"
      style="background: rgba(18, 25, 42, 0.78)"
    >
      <div class="flex items-center gap-2 text-[13px] font-bold text-slate-100">
        <History :size="15" :stroke-width="2.2" class="text-slate-300 shrink-0" />
        <span>Historial de movimientos</span>
      </div>

      <button
        type="button"
        class="h-7 px-3 rounded border border-[#3a558c] bg-[#152244] hover:border-slate-300 hover:text-white text-[11.5px] font-bold text-slate-200 flex items-center gap-1.5 cursor-pointer"
        @click="emit('close')"
      >
        <ArrowLeft :size="13" :stroke-width="2.3" class="shrink-0" />
        <span>Volver a la tienda</span>
      </button>
    </div>

    <!-- Tabla de movimientos -->
    <div class="flex-1 min-h-0 flex flex-col">
      <div
        v-if="loading"
        class="flex-1 rounded-lg border border-white/15 bg-[#0b1224]/75 flex items-center justify-center text-[13px] font-semibold text-slate-300"
      >
        Cargando historial...
      </div>

      <div
        v-else-if="entries.length === 0"
        class="flex-1 rounded-lg border border-white/15 bg-[#0b1224]/75 flex items-center justify-center text-[13px] font-semibold text-slate-300"
      >
        Todavía no realizaste compras ni regalos.
      </div>

      <div v-else class="flex-1 min-h-0 rounded-lg border border-white/15 bg-[#0b1224]/85 overflow-y-auto">
        <table class="w-full text-left border-collapse">
          <thead>
            <tr class="border-b border-white/10 bg-[#132042]/95 text-[11px] font-bold uppercase tracking-wider text-slate-300">
              <th class="py-2.5 pl-4 pr-2">Artículo</th>
              <th class="py-2.5 px-3 w-[104px]">Tipo</th>
              <th class="py-2.5 px-3 w-[132px]">Destinatario</th>
              <th class="py-2.5 px-3 w-[118px] text-right">Gastado</th>
              <th class="py-2.5 px-3 w-[118px] text-right">Saldo final</th>
              <th class="py-2.5 pl-3 pr-4 w-[132px] text-right">Fecha</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-white/[0.06] text-[12px]">
            <tr v-for="row in visibleRows" :key="row.id" class="hover:bg-white/[0.03]">
              <!-- Ícono + Nombre -->
              <td class="py-2 pl-4 pr-2">
                <div class="flex items-center gap-2.5 min-w-0">
                  <div class="w-8 h-8 rounded bg-[#14203d] border border-white/10 flex items-center justify-center shrink-0">
                    <GameItemIcon :item="row.asset" :alt="row.displayName" :size="26" />
                  </div>
                  <div class="min-w-0 flex items-center gap-1.5">
                    <span class="font-semibold text-slate-100 truncate">{{ row.displayName }}</span>
                    <span v-if="row.quantity > 1" class="text-[11px] font-bold text-slate-400 shrink-0">
                      x{{ row.quantity }}
                    </span>
                  </div>
                </div>
              </td>

              <!-- Tipo -->
              <td class="py-2 px-3">
                <span
                  class="inline-flex items-center gap-1 px-2 py-0.5 rounded text-[11px] font-bold border"
                  :class="
                    row.isGift
                      ? 'bg-emerald-500/15 border-emerald-400/35 text-emerald-300'
                      : 'bg-sky-500/15 border-sky-400/35 text-sky-300'
                  "
                >
                  <Gift v-if="row.isGift" :size="11" :stroke-width="2.3" class="shrink-0" />
                  <ShoppingBag v-else :size="11" :stroke-width="2.3" class="shrink-0" />
                  <span>{{ row.isGift ? 'Regalo' : 'Compra' }}</span>
                </span>
              </td>

              <!-- Destinatario -->
              <td class="py-2 px-3 truncate">
                <span v-if="row.isGift && row.targetCharName" class="font-bold text-[#ffe45e]">
                  {{ row.targetCharName }}
                </span>
                <span v-else class="text-slate-500">—</span>
              </td>

              <!-- Gastado (XC o SC) -->
              <td class="py-2 px-3 text-right">
                <div class="inline-flex items-center justify-end gap-1.5 tabular-nums font-bold">
                  <img v-if="row.isXC" :src="xcIcon" alt="XC" class="w-3.5 h-3.5 shrink-0 object-contain pointer-events-none" draggable="false" />
                  <img v-else :src="scIcon" alt="SC" class="w-3.5 h-3.5 shrink-0 object-contain pointer-events-none" draggable="false" />
                  <span :class="row.isXC ? 'text-[#ffe45e]' : 'text-purple-300'">
                    -{{ formatCoins(row.pricePaid) }} {{ row.currencyShort }}
                  </span>
                </div>
              </td>

              <!-- Saldo final tras el movimiento -->
              <td class="py-2 px-3 text-right tabular-nums font-semibold text-slate-200 whitespace-nowrap">
                {{ formatCoins(row.balanceAfter) }} {{ row.currencyShort }}
              </td>

              <!-- Fecha -->
              <td class="py-2 pl-3 pr-4 text-right text-[11px] text-slate-400 tabular-nums whitespace-nowrap">
                {{ row.createdAt }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Paginación -->
      <div
        v-if="!loading && totalPages > 1"
        class="shrink-0 pt-2.5 mt-2 border-t border-white/10 flex items-center justify-between text-[11px] text-slate-300"
      >
        <span class="tabular-nums">
          {{ entries.length }} movimientos · Página {{ page }} de {{ totalPages }}
        </span>
        <div class="flex items-center gap-1.5">
          <button
            type="button"
            :disabled="page <= 1"
            class="h-7 px-2.5 rounded border border-[#3a558c] bg-[#152244] hover:border-[#c7a14a] text-[11px] font-bold text-slate-200 flex items-center gap-1 disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer"
            @click="page--"
          >
            <ChevronLeft :size="13" :stroke-width="2.4" class="shrink-0" />
            <span>Anterior</span>
          </button>
          <button
            type="button"
            :disabled="page >= totalPages"
            class="h-7 px-2.5 rounded border border-[#3a558c] bg-[#152244] hover:border-[#c7a14a] text-[11px] font-bold text-slate-200 flex items-center gap-1 disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer"
            @click="page++"
          >
            <span>Siguiente</span>
            <ChevronRight :size="13" :stroke-width="2.4" class="shrink-0" />
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
