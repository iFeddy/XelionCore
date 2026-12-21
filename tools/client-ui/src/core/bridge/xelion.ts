// Typed bridge between Vue 3 UI and Fiesta.bin (via xelion-ui-host.exe Named Pipe)
// Automatically falls back to an in-browser mock when developing in Chrome/Edge.

export type XelionEventHandler<T = unknown> = (payload: T) => void

interface NativeXelionBridge {
  send?: (event: string, jsonPayload: string) => void
  setKeyboardFocus?: (focused: boolean) => void
  __dispatch?: (event: string, jsonPayload: string) => void
}

declare global {
  interface Window {
    xelion?: NativeXelionBridge
  }
}

const listeners = new Map<string, Set<XelionEventHandler>>()

function emitLocal(event: string, payload: unknown): void {
  const set = listeners.get(event)
  if (!set) return
  for (const cb of set) {
    try {
      cb(payload)
    } catch (err) {
      console.error(`[xelion-bridge] Error in handler for "${event}":`, err)
    }
  }
}

function handleMockEvent(event: string, data: unknown): void {
  setTimeout(() => {
    if (event === 'ui:ping') {
      emitLocal('game:pong', { ok: true, tick: Date.now(), echo: data, mock: true })
    } else if (event === 'shop:buy') {
      emitLocal('shop:buyResult', { ok: true, message: 'Compra simulada (modo navegador)', item: data })
    } else if (event === 'pet:summon') {
      emitLocal('pet:status', { ok: true, state: 'summoned', pet: data })
    } else if (event === 'pet:requestSync') {
      emitLocal('pet:sync', {
        summoned: true,
        pet: {
          handle: 60000,
          petRegNum: 1,
          pupId: 1,
          pupIdx: 'P_Slime',
          speciesName: 'Limo domado',
          name: 'KingSlime',
          itemId: 63804,
          itemSlot: 29,
          hp: 100,
          maxHp: 100,
          sp: 50,
          maxSp: 50,
          mind: 72,
          mindLabel: 'Alegre',
          mindFrac: 250,
          stress: 5,
          stressFrac: -100,
          mapId: 'Rou',
          x: 7215,
          y: 6820,
          dir: 45,
          dirDeg: 90,
          targetX: 7240,
          targetY: 6835,
          isMoving: true,
          isRunning: true,
          moveSpeed: 130,
          baseSpeed: 130,
          distToMaster: 38,
          aiActive: true,
          pendingNewName: false,
          masterCalling: false,
          followTargetHandle: 10000,
          followGap: 40,
          followStop: 500,
          animationIndex: 'idle',
          summonedSeconds: 185,
        },
      })
    } else if (event === 'attendance:claim') {
      emitLocal('attendance:claimed', { ok: true, day: (data as { day?: number })?.day ?? 1 })
    }
  }, 60)
}

const isNative = typeof window !== 'undefined' && typeof window.xelion?.send === 'function'

if (typeof window !== 'undefined') {
  window.xelion = window.xelion || {}
  window.xelion.__dispatch = (event: string, jsonPayload: string) => {
    let parsed: unknown = null
    if (jsonPayload) {
      try {
        parsed = JSON.parse(jsonPayload)
      } catch {
        parsed = jsonPayload
      }
    }
    emitLocal(event, parsed)
  }
}

export const xelion = {
  isNative,

  send<T = Record<string, unknown>>(event: string, data?: T): void {
    const serialized = data === undefined ? '{}' : JSON.stringify(data)
    if (typeof window !== 'undefined' && typeof window.xelion?.send === 'function') {
      window.xelion.send(event, serialized)
    } else {
      handleMockEvent(event, data ?? {})
    }
  },

  on<T = unknown>(event: string, cb: XelionEventHandler<T>): () => void {
    let set = listeners.get(event)
    if (!set) {
      set = new Set()
      listeners.set(event, set)
    }
    const wrapped = cb as XelionEventHandler
    set.add(wrapped)
    return () => {
      set?.delete(wrapped)
    }
  },

  setKeyboardFocus(focused: boolean): void {
    if (typeof window !== 'undefined' && typeof window.xelion?.setKeyboardFocus === 'function') {
      window.xelion.setKeyboardFocus(focused)
    }
  },
}
