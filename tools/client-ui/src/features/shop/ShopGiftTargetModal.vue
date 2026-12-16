<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowRight, Gift, Search, X } from 'lucide-vue-next'
import GameItemIcon from '../../shared/components/GameItemIcon.vue'
import type { ResolvedShopItem } from './types'

const props = defineProps<{
  item: ResolvedShopItem
  loading: boolean
  errorMessage?: string
  errorHighlight?: string
}>()

const emit = defineEmits<{
  submit: [charName: string]
  cancel: []
}>()

const charName = ref('')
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
    charName.value = ''
    imgFailed.value = false
  },
)

const errorParts = computed<{ before: string; match: string; after: string } | null>(() => {
  const msg = props.errorMessage
  const h = props.errorHighlight?.trim()
  if (!msg || !h) return null
  const idx = msg.indexOf(h)
  if (idx === -1) return null
  return {
    before: msg.slice(0, idx),
    match: h,
    after: msg.slice(idx + h.length),
  }
})

function handleSubmit() {
  const trimmed = charName.value.trim()
  if (!trimmed || props.loading) return
  emit('submit', trimmed)
}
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
      <!-- Header compacto neutro -->
      <div
        class="px-3.5 py-1.5 flex items-center justify-between border-b border-white/10"
        style="background: linear-gradient(90deg, #222f86 0%, #152b63 100%)"
      >
        <div class="flex items-center gap-1.5 text-[12px] font-bold text-slate-100">
          <Gift :size="14" :stroke-width="2.3" class="shrink-0" />
          <span>Enviar regalo</span>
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
      <div class="px-5 py-4 flex flex-col items-center text-center gap-3">
        <div class="relative w-14 h-14 flex items-center justify-center">
          <img
            v-if="resolvedImageSrc && !imgFailed"
            :src="resolvedImageSrc"
            :alt="item.displayName"
            class="w-14 h-14 object-contain rounded pointer-events-none"
            draggable="false"
            @error="imgFailed = true"
          />
          <GameItemIcon v-else :item="item.asset" :alt="item.displayName" :size="36" fallback-class="text-[#ffe45e]" />
        </div>

        <p class="text-[13px] leading-relaxed text-slate-100">
          ¿A qué personaje querés regalar
          <span class="text-[#ffe45e] font-bold">{{ item.displayName }}</span>?
        </p>

        <div class="w-full relative flex items-center">
          <Search
            :size="14"
            :stroke-width="2.2"
            class="pointer-events-none absolute left-2.5 text-slate-400 shrink-0"
          />
          <input
            v-model="charName"
            type="text"
            maxlength="40"
            placeholder="Nombre del personaje..."
            class="w-full h-9 pl-8 pr-3 rounded-md bg-[#0c1428] border border-[#3a558c] focus:border-[#ffe45e] focus:outline-none text-[12.5px] text-white placeholder-slate-400 select-text"
            @keydown.enter.prevent="handleSubmit"
          />
        </div>

        <p v-if="errorMessage" class="text-[11.5px] leading-snug text-red-400">
          <template v-if="errorParts">
            {{ errorParts.before }}<span class="text-[#ffe45e] font-bold">{{ errorParts.match }}</span>{{ errorParts.after }}
          </template>
          <template v-else>
            {{ errorMessage }}
          </template>
        </p>
      </div>

      <!-- Footer -->
      <div class="px-5 pb-4 pt-1 flex items-center justify-center gap-3">
        <button
          type="button"
          :disabled="!charName.trim() || loading"
          class="h-8 min-w-[112px] px-5 rounded-md border border-[#ffe45e] bg-gradient-to-b from-[#ffe45e] to-[#c7a14a] hover:from-[#fff2a6] hover:to-[#e0b85c] hover:border-white active:from-[#e0b85c] active:to-[#a88232] flex items-center justify-center gap-1.5 text-[12px] font-extrabold text-[#0e1936] cursor-pointer disabled:opacity-45 disabled:cursor-not-allowed"
          @click="handleSubmit"
        >
          <span>{{ loading ? 'Buscando...' : 'Siguiente' }}</span>
          <ArrowRight v-if="!loading" :size="14" :stroke-width="2.6" class="shrink-0" />
        </button>

        <button
          type="button"
          class="h-8 min-w-[104px] px-5 rounded-md border border-[#3a558c] bg-[#152244] hover:border-[#c7a14a] hover:text-white flex items-center justify-center gap-1.5 text-[12px] font-bold text-slate-200 cursor-pointer"
          @click="emit('cancel')"
        >
          <X :size="14" :stroke-width="2.4" class="shrink-0" />
          <span>Cancelar</span>
        </button>
      </div>
    </div>
  </div>
</template>
