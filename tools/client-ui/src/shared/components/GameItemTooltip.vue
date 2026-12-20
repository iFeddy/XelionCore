<script setup lang="ts">
import { computed } from 'vue'
import type { GameItemAsset } from '../gameAssets'
import GameItemIcon from './GameItemIcon.vue'

const props = defineProps<{
  visible: boolean
  x: number
  y: number
  item?: GameItemAsset | null
  fallbackName?: string
  quantity?: number
}>()

const TOOLTIP_WIDTH = 256
const TOOLTIP_HEIGHT = 112
const OFFSET = 14

const positionStyle = computed(() => {
  const vw = typeof window !== 'undefined' ? window.innerWidth : 1024
  const vh = typeof window !== 'undefined' ? window.innerHeight : 768

  let left = props.x + OFFSET
  let top = props.y + OFFSET

  if (left + TOOLTIP_WIDTH > vw - 8) {
    left = Math.max(8, props.x - TOOLTIP_WIDTH - OFFSET)
  }
  if (top + TOOLTIP_HEIGHT > vh - 8) {
    top = Math.max(8, props.y - TOOLTIP_HEIGHT - OFFSET)
  }

  return {
    transform: `translate3d(${Math.round(left)}px, ${Math.round(top)}px, 0)`,
  }
})

const displayName = computed(() => props.item?.name || props.fallbackName || 'Recompensa')
</script>

<template>
  <Teleport to="body">
    <div
      v-if="visible"
      :style="positionStyle"
      class="fixed top-0 left-0 z-[9999] w-64 will-change-transform pointer-events-none select-none rounded-lg border border-[#dddddd] outline outline-1 outline-[#080b12] bg-[#0b101b]/[0.97] p-2.5 shadow-[inset_0_0_0_1px_#162036,0_6px_16px_rgba(0,0,0,0.85)]"
    >
      <div class="flex items-start gap-2.5">
        <div
          class="size-10 rounded-md bg-gradient-to-b from-[#1e293b] to-[#0f172a] border border-white/15 flex items-center justify-center shrink-0 relative"
        >
          <GameItemIcon :item="item" :alt="displayName" :size="32" />
          <span
            v-if="quantity && quantity > 1"
            class="absolute bottom-0.5 right-0.5 text-[10px] font-bold text-white leading-none [text-shadow:0_1px_2px_#000]"
          >
            x{{ quantity }}
          </span>
        </div>

        <div class="min-w-0 flex-1">
          <div class="text-[12px] font-bold text-[#ffe45e] leading-snug [text-shadow:0_1px_2px_#000]">
            {{ displayName }}
          </div>
          <div class="mt-0.5 flex flex-wrap items-center gap-1.5 text-[10px] text-slate-300">
            <span v-if="quantity && quantity >= 1" class="font-semibold text-white">
              Cantidad: x{{ quantity }}
            </span>
            <span v-if="item?.demandLv && item.demandLv > 0" class="text-slate-400">
              · Nv. {{ item.demandLv }}
            </span>
          </div>
        </div>
      </div>

      <p
        v-if="item?.description"
        class="mt-2 pt-2 border-t border-white/10 text-[11px] leading-relaxed text-slate-200 whitespace-pre-line"
      >
        {{ item.description }}
      </p>
    </div>
  </Teleport>
</template>
