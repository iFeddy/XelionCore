<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowLeft, ChevronLeft, ChevronRight, Clock } from 'lucide-vue-next'
import { getGameItemById } from '../../shared/gameAssets'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import type { ShopLimitedItem } from './types'

const props = defineProps<{
  items: ShopLimitedItem[]
  loading: boolean
}>()

const emit = defineEmits<{
  close: []
}>()

const PAGE_SIZE = 8
const page = ref(1)

watch(
  () => props.items.length,
  () => {
    page.value = 1
  },
)

const totalPages = computed(() => Math.max(1, Math.ceil(props.items.length / PAGE_SIZE)))

const visibleRows = computed(() => {
  const start = (page.value - 1) * PAGE_SIZE
  return props.items.slice(start, start + PAGE_SIZE).map((entry) => {
    const asset = getGameItemById(entry.itemId)
    return {
      ...entry,
      asset,
      displayName: asset?.name || `Objeto #${entry.itemId}`,
      description: asset?.description || '',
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
        <Clock :size="15" :stroke-width="2.2" class="text-[#ffe45e] shrink-0" />
        <span>Mis Objetos Limitados</span>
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

    <!-- Tabla de objetos con tiempo limitado -->
    <div class="flex-1 min-h-0 flex flex-col">
      <div
        v-if="loading"
        class="flex-1 rounded-lg border border-white/15 bg-[#0b1224]/75 flex items-center justify-center text-[13px] font-semibold text-slate-300"
      >
        Cargando objetos limitados...
      </div>

      <div
        v-else-if="items.length === 0"
        class="flex-1 rounded-lg border border-white/15 bg-[#0b1224]/75 flex items-center justify-center text-[13px] font-semibold text-slate-300"
      >
        No tenés objetos de tiempo limitado activos en este personaje.
      </div>

      <div v-else class="flex-1 min-h-0 rounded-lg border border-white/15 bg-[#0b1224]/85 overflow-y-auto">
        <table class="w-full text-left border-collapse">
          <thead>
            <tr class="border-b border-white/10 bg-[#132042]/95 text-[11px] font-bold uppercase tracking-wider text-slate-300">
              <th class="py-2.5 pl-4 pr-3">Objeto</th>
              <th class="py-2.5 pl-3 pr-4 w-[220px] text-right">Vigencia</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-white/[0.06] text-[12px]">
            <tr v-for="row in visibleRows" :key="row.key" class="hover:bg-white/[0.03]">
              <!-- Ícono + Nombre + Descripción -->
              <td class="py-2.5 pl-4 pr-3">
                <div class="flex items-start gap-3 min-w-0">
                  <div class="w-10 h-10 rounded-md bg-[#14203d] border border-white/10 flex items-center justify-center shrink-0 mt-0.5">
                    <GameItemIcon :item="row.asset" :alt="row.displayName" :size="32" />
                  </div>
                  <div class="min-w-0 flex-1">
                    <div class="font-bold text-slate-100 truncate">{{ row.displayName }}</div>
                    <p
                      v-if="row.description"
                      class="mt-0.5 text-[11px] leading-snug text-slate-400 line-clamp-2"
                    >
                      {{ row.description }}
                    </p>
                  </div>
                </div>
              </td>

              <!-- Fecha (Desde si tiene + Hasta) -->
              <td class="py-2.5 pl-3 pr-4 text-right align-middle whitespace-nowrap tabular-nums">
                <div class="inline-flex flex-col items-end gap-0.5">
                  <div v-if="row.startDate" class="text-[11px] text-slate-400">
                    <span class="font-semibold text-slate-500">Desde:</span> {{ row.startDate }}
                  </div>
                  <div
                    class="text-[12px] font-bold"
                    :class="row.expired ? 'text-red-400' : 'text-[#ffe45e]'"
                  >
                    <span class="font-semibold text-slate-400">Hasta:</span> {{ row.endDate }}
                  </div>
                </div>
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
          {{ items.length }} objetos · Página {{ page }} de {{ totalPages }}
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
