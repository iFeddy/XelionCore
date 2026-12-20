<script setup lang="ts">
import { computed } from 'vue'
import { Backpack, Coins, Heart, MapPin, Shield, Skull, Sparkles, Star, Users } from 'lucide-vue-next'
import { useCharSelectStore } from './charSelectStore'

const CLASS_NAMES: Record<number, string> = {
  1: 'Luchador',
  2: 'Luchador Inteligente',
  3: 'Guerrero',
  4: 'Gladiador',
  5: 'Caballero',
  6: 'Clérigo',
  7: 'Sumo Clérigo',
  8: 'Paladín',
  9: 'Caballero Sagrado',
  10: 'Guardián',
  11: 'Arquero',
  12: 'Halcón',
  13: 'Explorador',
  14: 'Tirador',
  15: 'Guardabosques',
  16: 'Mago',
  17: 'Mago Sabio',
  18: 'Hechicero',
  19: 'Brujo',
  20: 'Mago Oscuro',
  21: 'Tramposo',
  22: 'Pícaro',
  23: 'Asesino',
  24: 'Espectro',
  25: 'Reaper',
  26: 'Cruzado',
  27: 'Templario',
}

const csStore = useCharSelectStore()
const ch = computed(() => csStore.selectedChar)
const className = computed(() => CLASS_NAMES[ch.value.classId] ?? `Clase #${ch.value.classId}`)

function fmtNum(n: number): string {
  return Math.max(0, Math.floor(n)).toLocaleString('es-AR')
}
</script>

<template>
  <div class="select-none space-y-2.5 text-[11px]">
    <!-- Nombre, clase y nivel -->
    <div class="flex items-center justify-between gap-2 pb-2 border-b border-white/10">
      <div class="min-w-0">
        <div class="text-[13px] font-bold text-[#ffe45e] truncate leading-tight [text-shadow:0_1px_1px_#000]">
          {{ ch.name }}
        </div>
        <div class="flex items-center gap-1 text-[10px] text-slate-200 leading-tight mt-0.5">
          <Shield :size="11" class="text-cyan-300 shrink-0" />
          <span class="truncate">{{ className }}</span>
        </div>
      </div>
      <span
        class="shrink-0 px-2 py-0.5 rounded-md bg-black/45 border border-[#c7a14a]/70 text-[11px] font-bold text-[#ffe45e]"
      >
        Nv. {{ ch.level }}
      </span>
    </div>

    <!-- HP / SP -->
    <div class="grid grid-cols-2 gap-1.5">
      <div class="flex items-center justify-between px-2 py-1.5 rounded-md bg-red-950/60 border border-red-500/35">
        <span class="flex items-center gap-1 text-red-300 font-semibold">
          <Heart :size="12" /> HP
        </span>
        <span class="font-bold text-white">{{ fmtNum(ch.hp) }}</span>
      </div>
      <div class="flex items-center justify-between px-2 py-1.5 rounded-md bg-blue-950/60 border border-blue-500/35">
        <span class="flex items-center gap-1 text-sky-300 font-semibold">
          <Sparkles :size="12" /> SP
        </span>
        <span class="font-bold text-white">{{ fmtNum(ch.sp) }}</span>
      </div>
    </div>

    <!-- Cash, Mochila, Fama, Kills -->
    <div class="grid grid-cols-2 gap-1.5">
      <div class="px-2 py-1.5 rounded-md bg-slate-900/80 border border-white/10">
        <div class="flex items-center gap-1 text-[10px] text-amber-300/90">
          <Coins :size="11" /> Cash
        </div>
        <div class="font-bold text-white mt-0.5">{{ fmtNum(csStore.cash) }}</div>
      </div>

      <div class="px-2 py-1.5 rounded-md bg-slate-900/80 border border-white/10">
        <div class="flex items-center gap-1 text-[10px] text-emerald-300/90">
          <Backpack :size="11" /> Mochila
        </div>
        <div class="font-bold text-white mt-0.5">
          {{ ch.inventoryCount }} / {{ ch.inventoryMax }}
        </div>
      </div>

      <div class="px-2 py-1.5 rounded-md bg-slate-900/80 border border-white/10">
        <div class="flex items-center gap-1 text-[10px] text-yellow-300/90">
          <Star :size="11" /> Fama
        </div>
        <div class="font-bold text-white mt-0.5">{{ fmtNum(ch.fame) }}</div>
      </div>

      <div class="px-2 py-1.5 rounded-md bg-slate-900/80 border border-white/10">
        <div class="flex items-center gap-1 text-[10px] text-rose-300/90">
          <Skull :size="11" /> Kills
        </div>
        <div class="font-bold text-white mt-0.5">{{ fmtNum(ch.kills) }}</div>
      </div>
    </div>

    <!-- Spawn y Amigos online -->
    <div class="space-y-1.5 pt-1 border-t border-white/10">
      <div class="flex items-center justify-between gap-2 px-2 py-1.5 rounded-md bg-slate-900/75 border border-white/10">
        <span class="flex items-center gap-1.5 text-slate-300 shrink-0">
          <MapPin :size="12" class="text-cyan-300" /> Spawn
        </span>
        <span class="font-semibold text-white truncate" :title="`${ch.mapName} (${ch.x}, ${ch.y})`">
          {{ ch.mapName || ch.mapCode || 'Desconocido' }}
        </span>
      </div>

      <div class="flex items-center justify-between gap-2 px-2 py-1.5 rounded-md bg-slate-900/75 border border-white/10">
        <span class="flex items-center gap-1.5 text-slate-300">
          <Users :size="12" class="text-emerald-400" /> Amigos online
        </span>
        <span class="font-bold text-emerald-300">
          {{ ch.friendsOnline }} / {{ ch.friendsTotal }}
        </span>
      </div>
    </div>
  </div>
</template>
