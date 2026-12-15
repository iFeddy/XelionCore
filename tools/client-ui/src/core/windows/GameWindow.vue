<script setup lang="ts">
import { ref } from 'vue'
import { useWindowStore } from './windowStore'
import type { WindowId } from './windowRegistry'
import skinUrl from '../../assets/skin.png'
import { X } from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    id: WindowId
    title: string
    x: number
    y: number
    width: number
    zIndex: number
    image?: string
    showHelp?: boolean
  }>(),
  {
    showHelp: false,
  },
)

const store = useWindowStore()
const dragging = ref(false)
let dragOffsetX = 0
let dragOffsetY = 0

function onTitlePointerDown(e: MouseEvent) {
  if (e.button !== 0) return
  store.focus(props.id)
  dragging.value = true
  dragOffsetX = e.clientX - props.x
  dragOffsetY = e.clientY - props.y

  const onMove = (ev: MouseEvent) => {
    if (!dragging.value) return
    store.move(props.id, ev.clientX - dragOffsetX, ev.clientY - dragOffsetY)
  }
  const onUp = () => {
    dragging.value = false
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}
</script>

<template>
  <section class="fixed top-0 left-0 will-change-transform bg-[#121622] bg-no-repeat bg-[length:100%_100%]
           border border-[#dddddd] outline outline-1 outline-[#080b12] rounded-tl-[1.8rem] rounded-t-2xl
         shadow-[inset_0_0_0_1px_#162036,0_6px_16px_rgba(0,0,0,0.85)]
         text-slate-100 pointer-events-auto [font-family:Tahoma,Arial,sans-serif]" :style="{
          transform: `translate3d(${x}px, ${y}px, 0)`,
          width: `${width}px`,
          zIndex,
          backgroundImage: `url(${skinUrl})`,
        }" @mousedown="store.focus(id)" :class="image ? 'rounded-tl-[2.0rem]' : ''">
    <header class="relative flex items-center justify-center h-6 select-none cursor-move
             rounded-t-2xl
             bg-gradient-to-b from-[#222f86] via-[#12166b] to-[#113f84]
             border-b border-[#c7a14a]
             shadow-[inset_0_1px_0_rgba(147,197,253,0.35),inset_0_-1px_0_rgba(0,0,0,0.85),0_2px_4px_rgba(0,0,0,0.65)]
             [font-family:Tahoma,Arial,sans-serif]" :class="image ? 'rounded-tl-[2rem] mb-6' : ''"
      @mousedown="onTitlePointerDown">
      <!-- Medallón izquierdo con aro dorado (solo si tiene image) -->
      <div v-if="image" class="absolute -left-1.5 -top-4 size-18 rounded-full flex items-center justify-center pointer-events-none
               bg-gradient-to-b from-[#f3d47a] via-[#b88935] to-[#5e4214] p-[2px]
               shadow-[0_2px_4px_rgba(0,0,0,0.85)]">
        <div class="w-full h-full rounded-full flex items-center justify-center overflow-hidden
            bg-gradient-to-b from-[#1e3563] to-[#0b1326]
            border border-[#2b1d08] shadow-[inset_0_1px_2px_rgba(0,0,0,0.9)]">
          <img :src="image" alt="" class="w-full h-full rounded-full object-cover" />
        </div>
      </div>

      <!-- Título centrado -->
      <span class="text-[12px] font-light tracking-[0.02em] text-[#ffe45e] truncate
               [text-shadow:0_1px_1px_rgba(0,0,0,0.95)]">
        {{ title }}
      </span>

      <!-- Controles derechos: botón [?] cuadrado biselado + botón [X] circular dorado -->
      <div class="absolute right-3 flex items-center gap-1" @mousedown.stop>
        <button v-if="showHelp" type="button" class="size-4 rounded-full flex items-center justify-center p-[2px]
         bg-gradient-to-b from-[#f3d47a] via-[#b88935] to-[#5e4214]
         shadow-[0_1px_2px_rgba(0,0,0,0.9)]
         hover:brightness-200 active:scale-95 transition" title="Ayuda">
          <span class="w-full h-full rounded-full flex items-center justify-center
           bg-gradient-to-b from-[#26344d] to-[#101724] text-[9px]">
            ?
          </span>
        </button>

        <button type="button" class="size-4 rounded-full flex items-center justify-center p-[2px]
         bg-gradient-to-b from-[#f3d47a] via-[#b88935] to-[#5e4214]
         shadow-[0_1px_2px_rgba(0,0,0,0.9)]
         hover:brightness-200 active:scale-95 transition" title="Cerrar (ESC)" @click="store.close(id)">
          <span class="w-full h-full rounded-full flex items-center justify-center
           bg-gradient-to-b from-[#26344d] to-[#101724]">
            <X :size="10" :stroke-width="2.6" class="block text-[#ffe45e] drop-shadow-[0_1px_0_#000]" />
          </span>
        </button>
      </div>
    </header>

    <div class="p-4">
      <slot />
    </div>
  </section>
</template>