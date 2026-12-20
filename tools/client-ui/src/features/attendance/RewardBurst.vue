<script setup lang="ts">
const SPARKS = [
  { dx: '-46px', dy: '-58px', rot: '-25deg', color: '#ffe45e', w: '5px', h: '3px' },
  { dx: '-18px', dy: '-72px', rot: '15deg', color: '#34d399', w: '4px', h: '4px' },
  { dx: '16px', dy: '-74px', rot: '-18deg', color: '#ffe45e', w: '5px', h: '3px' },
  { dx: '48px', dy: '-56px', rot: '32deg', color: '#60a5fa', w: '4px', h: '3px' },
  { dx: '-64px', dy: '-26px', rot: '40deg', color: '#f59e0b', w: '5px', h: '3px' },
  { dx: '64px', dy: '-24px', rot: '-35deg', color: '#f87171', w: '5px', h: '3px' },
  { dx: '-58px', dy: '14px', rot: '-20deg', color: '#34d399', w: '4px', h: '3px' },
  { dx: '58px', dy: '16px', rot: '25deg', color: '#ffe45e', w: '4px', h: '3px' },
  { dx: '-36px', dy: '44px', rot: '18deg', color: '#ffffff', w: '4px', h: '4px' },
  { dx: '38px', dy: '42px', rot: '-28deg', color: '#60a5fa', w: '4px', h: '3px' },
  { dx: '0px', dy: '52px', rot: '12deg', color: '#f59e0b', w: '5px', h: '3px' },
  { dx: '0px', dy: '-48px', rot: '-10deg', color: '#ffffff', w: '4px', h: '4px' },
]
</script>

<template>
  <span class="xelion-ring" />
  <span
    v-for="(s, idx) in SPARKS"
    :key="idx"
    class="xelion-spark"
    :style="{
      '--dx': s.dx,
      '--dy': s.dy,
      '--rot': s.rot,
      width: s.w,
      height: s.h,
      backgroundColor: s.color,
    }"
  />
</template>

<style scoped>
.xelion-ring {
  position: absolute;
  inset: -2px;
  border-radius: 0.5rem;
  border: 2px solid #ffe45e;
  pointer-events: none;
  animation: xelion-ring-pulse 450ms ease-out forwards;
}

.xelion-spark {
  position: absolute;
  top: 40%;
  left: 50%;
  border-radius: 1px;
  pointer-events: none;
  z-index: 40;
  animation: xelion-burst 750ms cubic-bezier(0.16, 1, 0.3, 1) forwards;
}

@keyframes xelion-ring-pulse {
  0% {
    opacity: 1;
    transform: scale(0.95);
  }
  100% {
    opacity: 0;
    transform: scale(1.22);
  }
}

@keyframes xelion-burst {
  0% {
    opacity: 1;
    transform: translate(-50%, -50%) rotate(var(--rot));
  }
  75% {
    opacity: 1;
  }
  100% {
    opacity: 0;
    transform: translate(calc(-50% + var(--dx)), calc(-50% + var(--dy))) rotate(var(--rot));
  }
}
</style>