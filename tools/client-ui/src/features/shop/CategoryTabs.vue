<script setup lang="ts">
import type { Component } from 'vue'
import { Clock, Flame, LayoutGrid, Percent, Sparkles } from 'lucide-vue-next'
import { SHOP_SUB_TABS, type ShopSubTab } from './types'

defineProps<{
  activeTab: ShopSubTab
}>()

const emit = defineEmits<{
  'update:activeTab': [tab: ShopSubTab]
}>()

const tabIcons: Record<ShopSubTab, Component> = {
  Todos: LayoutGrid,
  Ofertas: Percent,
  Nuevo: Sparkles,
  Popular: Flame,
  Limitado: Clock,
}
</script>

<template>
  <div
    class="mx-6 mb-3.5 rounded-md px-2 flex items-center select-none border border-white/15"
    style="background: rgba(18, 25, 42, 0.72)"
  >
    <button
      v-for="tab in SHOP_SUB_TABS"
      :key="tab.id"
      type="button"
      class="relative h-10 px-4 flex items-center justify-center gap-1.5 text-[13px] font-bold tracking-wide transition-colors cursor-pointer"
      :class="
        activeTab === tab.id
          ? 'text-[#ffe45e] [text-shadow:0_1px_1px_rgba(0,0,0,0.85)]'
          : 'text-slate-300 hover:text-white'
      "
      @click="emit('update:activeTab', tab.id)"
    >
      <component :is="tabIcons[tab.id]" :size="14" :stroke-width="2.2" class="shrink-0" />
      <span>{{ tab.label }}</span>

      <span
        v-if="activeTab === tab.id"
        class="absolute left-3 right-3 bottom-0 h-[3px] rounded-t bg-[#ffe45e]"
      />
    </button>
  </div>
</template>
