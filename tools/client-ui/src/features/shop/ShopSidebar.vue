<script setup lang="ts">
import { ArrowLeft, Clock, Search, X } from 'lucide-vue-next'
import type { ShopCategory } from './types'

const props = defineProps<{
  categories: ShopCategory[]
  activeCategoryId: number // 0 = Todos
  searchQuery: string
  limitedActive?: boolean
}>()

const emit = defineEmits<{
  'update:activeCategoryId': [id: number]
  'update:searchQuery': [val: string]
  back: []
  openRewards: []
}>()

function onSearchInput(ev: Event) {
  emit('update:searchQuery', (ev.target as HTMLInputElement).value)
}

function clearSearch() {
  emit('update:searchQuery', '')
}
</script>

<template>
  <aside
    class="relative w-[17%] min-w-[190px] max-w-[245px] h-full shrink-0 flex flex-col overflow-hidden select-none"
    style="
      background: linear-gradient(180deg, rgba(16, 30, 64, 0.96) 0%, rgba(10, 20, 44, 0.98) 100%);
      border-right: 1px solid rgba(147, 197, 253, 0.2);
    "
  >
    <!-- Botón superior Volver -->
    <div class="relative z-10 pt-4 px-3.5 pb-3 border-b border-white/[0.08]">
      <button
        type="button"
        class="group flex items-center gap-2.5 text-slate-200 hover:text-[#ffe45e] transition-colors cursor-pointer"
        @click="emit('back')"
      >
        <span
          class="w-7 h-7 rounded-md bg-[#1a2744] border border-[#c7a14a]/80 group-hover:border-[#ffe45e] group-hover:bg-[#222f86] flex items-center justify-center shrink-0"
        >
          <ArrowLeft :size="15" :stroke-width="2.4" class="text-[#ffe45e]" />
        </span>
        <span class="text-[14px] font-bold tracking-wide [text-shadow:0_1px_2px_rgba(0,0,0,0.8)]">
          Salir
        </span>
      </button>
    </div>

    <!-- Buscador -->
    <div class="relative z-10 px-3 pt-3 pb-2">
      <div class="relative flex items-center">
        <Search
          :size="13"
          :stroke-width="2.2"
          class="pointer-events-none absolute left-2.5 text-slate-400"
        />
        <input
          type="text"
          :value="props.searchQuery"
          placeholder="Buscar artículo..."
          class="w-full h-8 pl-8 pr-7 rounded-md bg-[#0c1428] border border-[#3a558c]/85 focus:border-[#ffe45e] focus:outline-none text-[12px] text-white placeholder-slate-400 select-text"
          @input="onSearchInput"
        />
        <button
          v-if="props.searchQuery"
          type="button"
          class="absolute right-1.5 w-5 h-5 rounded flex items-center justify-center text-slate-400 hover:text-white cursor-pointer"
          title="Limpiar búsqueda"
          @click="clearSearch"
        >
          <X :size="12" :stroke-width="2.4" />
        </button>
      </div>
    </div>

    <!-- Categorías dinámicas desde MySQL (tShopCategory) -->
    <nav class="shop-sidebar-scroll relative z-10 flex-1 min-h-0 flex flex-col gap-1 px-2.5 py-1 overflow-y-auto">
      <button
        type="button"
        class="relative w-full h-[36px] shrink-0 px-3.5 rounded-md flex items-center justify-center text-[12.5px] font-bold tracking-wide transition-colors cursor-pointer"
        :class="
          activeCategoryId === 0
            ? 'text-[#ffe45e] border border-[#c7a14a] [text-shadow:0_1px_1px_rgba(0,0,0,0.9)]'
            : 'text-slate-300 hover:text-white hover:bg-white/[0.06] border border-transparent'
        "
        :style="
          activeCategoryId === 0
            ? 'background: linear-gradient(90deg, #222f86 0%, #1a346b 55%, #113f84 100%);'
            : ''
        "
        @click="emit('update:activeCategoryId', 0)"
      >
        <span
          v-if="activeCategoryId === 0"
          class="absolute left-0 top-1.5 bottom-1.5 w-[3px] rounded-r bg-[#ffe45e]"
        />
        <span>Todos</span>
      </button>

      <button
        v-for="cat in categories"
        :key="cat.id"
        type="button"
        class="relative w-full h-[36px] shrink-0 px-3.5 rounded-md flex items-center justify-center text-[12.5px] font-bold tracking-wide transition-colors cursor-pointer"
        :class="
          activeCategoryId === cat.id
            ? 'text-[#ffe45e] border border-[#c7a14a] [text-shadow:0_1px_1px_rgba(0,0,0,0.9)]'
            : 'text-slate-300 hover:text-white hover:bg-white/[0.06] border border-transparent'
        "
        :style="
          activeCategoryId === cat.id
            ? 'background: linear-gradient(90deg, #222f86 0%, #1a346b 55%, #113f84 100%);'
            : ''
        "
        @click="emit('update:activeCategoryId', cat.id)"
      >
        <span
          v-if="activeCategoryId === cat.id"
          class="absolute left-0 top-1.5 bottom-1.5 w-[3px] rounded-r bg-[#ffe45e]"
        />
        <span class="truncate">{{ cat.name }}</span>
        <span
          v-if="cat.hasBadge"
          class="absolute top-1.5 right-2.5 w-2 h-2 rounded-full bg-[#ef4444] border border-slate-100"
        />
      </button>
    </nav>

    <!-- Acción inferior -->
    <div class="relative z-10 px-3 pb-4 pt-3 border-t border-white/[0.08]">
      <button
        type="button"
        class="w-full py-2 px-3 rounded-md flex items-center justify-center gap-1.5 text-[11px] font-bold tracking-wide border transition-colors cursor-pointer"
        :class="
          props.limitedActive
            ? 'bg-[#222f86] border-[#ffe45e] text-[#ffe45e]'
            : 'text-[#f3d47a] hover:text-[#ffe45e] bg-[#162036]/90 hover:bg-[#1e2f52] border-[#c7a14a]/50'
        "
        @click="emit('openRewards')"
      >
        <Clock :size="14" :stroke-width="2.2" class="shrink-0" />
        <span>Mis Objetos Limitados</span>
      </button>
    </div>
  </aside>
</template>

<style scoped>
.shop-sidebar-scroll {
  scrollbar-width: none;
  -ms-overflow-style: none;
}

.shop-sidebar-scroll::-webkit-scrollbar {
  display: none;
}
</style>
