import { defineStore } from 'pinia'

export interface CharSummary {
  slot: number
  id: number
  name: string
  classId: number
  level: number
  hp: number
  sp: number
  fame: number
  money: number
  kills: number
  mapCode: string
  mapName: string
  x: number
  y: number
  inventoryCount: number
  inventoryMax: number
  friendsOnline: number
  friendsTotal: number
}

export interface CharSelectDataPayload {
  cash?: number
  characters?: CharSummary[]
}

const PREVIEW_CHAR: CharSummary = {
  slot: 0,
  id: 1,
  name: 'PreviewPJ',
  classId: 5,
  level: 115,
  hp: 14250,
  sp: 5320,
  fame: 12400,
  money: 985000,
  kills: 42,
  mapCode: 'Rou',
  mapName: 'Roumen',
  x: 5200,
  y: 4100,
  inventoryCount: 34,
  inventoryMax: 96,
  friendsOnline: 7,
  friendsTotal: 20,
}

export const useCharSelectStore = defineStore('charselect', {
  state: () => ({
    cash: 0,
    characters: [] as CharSummary[],
    selectedSlot: null as number | null,
  }),

  getters: {
    selectedChar(state): CharSummary {
      if (state.selectedSlot !== null) {
        const match = state.characters.find((c) => c.slot === state.selectedSlot)
        if (match) return match
      }
      return state.characters[0] ?? PREVIEW_CHAR
    },
  },

  actions: {
    setData(payload?: CharSelectDataPayload) {
      if (!payload) return
      if (typeof payload.cash === 'number') {
        this.cash = payload.cash
      }
      if (Array.isArray(payload.characters)) {
        this.characters = payload.characters
      }
    },

    setSelectedSlot(slot: number | null) {
      this.selectedSlot = slot
    },
  },
})
