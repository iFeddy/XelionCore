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
        pets: [
          {
            petRegNum: 1,
            pupId: 1,
            pupIdx: 'P_Slime',
            speciesName: 'Limo domado',
            role: 'Equilibrado',
            name: 'KingSlime',
            itemId: 63804,
            isActive: true,
            level: 12,
            maxLevel: 150,
            exp: 420,
            nextExp: 1000,
            hp: 488,
            maxHp: 488,
            sp: 126,
            maxSp: 126,
            str: 36,
            end: 30,
            int: 12,
            dex: 24,
            spr: 20,
            minDmg: 36,
            maxDmg: 59,
            def: 45,
            mDef: 32,
            hitRate: 107,
            evasion: 21,
            critRate: 6.65,
            attackRange: 75,
            attackSpeedMs: 1600,
            hpRegen: 6,
            spRegen: 3,
            mind: 72,
            mindLabel: 'Alegre',
            stress: 4,
            combatMode: 1,
          },
        ],
        activePetRegNum: 1,
        activeRuntime: {
          handle: 60000,
          aiActive: true,
          pendingNewName: false,
          masterCalling: false,
          isMoving: false,
          isRunning: false,
          mindFrac: 200,
          stressFrac: -100,
          combatTargetHandle: 0,
          animationIndex: 'idle',
          summonedSeconds: 185,
          distToMaster: 38,
        },
        cooldownRemainingSec: 0,
        maxLevel: 150,
        ownerLevel: 30,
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
