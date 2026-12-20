<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Gift } from 'lucide-vue-next'
import { getGameItemById, getGameItemByInx, type GameItemAsset } from '../gameAssets'

const props = withDefaults(
  defineProps<{
    item?: GameItemAsset | null
    itemInx?: string
    itemId?: number
    iconUrl?: string
    alt?: string
    size?: number
    dimmed?: boolean
    fallbackClass?: string
  }>(),
  {
    size: 28,
    dimmed: false,
    fallbackClass: 'text-slate-200',
  },
)

const imgFailed = ref(false)

const resolvedItem = computed<GameItemAsset | null>(() => {
  if (props.item) return props.item
  if (props.itemInx) return getGameItemByInx(props.itemInx)
  if (props.itemId) return getGameItemById(props.itemId)
  return null
})

const src = computed(() => props.iconUrl || resolvedItem.value?.iconUrl || '')

watch(src, () => {
  imgFailed.value = false
})
</script>

<template>
  <img
    v-if="src && !imgFailed"
    :src="src"
    :alt="alt || resolvedItem?.name || ''"
    :style="{ width: `${size}px`, height: `${size}px` }"
    class="object-contain select-none pointer-events-none shrink-0 [image-rendering:pixelated]"
    :class="dimmed ? 'opacity-45 grayscale-[30%]' : ''"
    draggable="false"
    @error="imgFailed = true"
  />
  <slot v-else name="fallback">
    <Gift :size="Math.max(16, Math.round(size * 0.78))" :stroke-width="1.8" :class="fallbackClass" />
  </slot>
</template>
