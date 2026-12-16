export interface GameItemAsset {
  id: number
  inxName: string
  name: string
  description: string
  demandLv: number
  grade: number
  itemClass: number
  iconFile: string
  iconIndex: number
  iconUrl: string
}

export interface GameMobAsset {
  id: number
  inxName: string
  name: string
  level: number
  maxHp: number
  maxSp: number
  walkSpeed: number
  runSpeed: number
  size: number
  gradeType: number
  mobType: number
  portrait: string
  iconUrl: string
}

interface XelionAssetBridge {
  getItemByInx?: (inx: string) => GameItemAsset | null
  getItemById?: (id: number) => GameItemAsset | null
  getMobByInx?: (inx: string) => GameMobAsset | null
  getMobById?: (id: number) => GameMobAsset | null
}

function getBridge(): XelionAssetBridge | undefined {
  return (window as unknown as { xelion?: XelionAssetBridge }).xelion
}

const byInxCache = new Map<string, GameItemAsset | null>()
const byIdCache = new Map<number, GameItemAsset | null>()

export function getGameItemByInx(inxName?: string | null): GameItemAsset | null {
  const key = inxName?.trim()
  if (!key) return null
  if (byInxCache.has(key)) return byInxCache.get(key) ?? null

  const fn = getBridge()?.getItemByInx
  if (typeof fn !== 'function') return null

  try {
    const res = fn(key) ?? null
    byInxCache.set(key, res)
    if (res && res.id > 0) byIdCache.set(res.id, res)
    return res
  } catch {
    return null
  }
}

export function getGameItemById(id?: number | null): GameItemAsset | null {
  if (!id || id <= 0) return null
  if (byIdCache.has(id)) return byIdCache.get(id) ?? null

  const fn = getBridge()?.getItemById
  if (typeof fn !== 'function') return null

  try {
    const res = fn(id) ?? null
    byIdCache.set(id, res)
    if (res?.inxName) byInxCache.set(res.inxName, res)
    return res
  } catch {
    return null
  }
}

const mobByInxCache = new Map<string, GameMobAsset | null>()
const mobByIdCache = new Map<number, GameMobAsset | null>()

export function getGameMobByInx(inxName?: string | null): GameMobAsset | null {
  const key = inxName?.trim()
  if (!key) return null
  if (mobByInxCache.has(key)) return mobByInxCache.get(key) ?? null

  const fn = getBridge()?.getMobByInx
  if (typeof fn !== 'function') return null

  try {
    const res = fn(key) ?? null
    mobByInxCache.set(key, res)
    if (res && res.id >= 0) mobByIdCache.set(res.id, res)
    return res
  } catch {
    return null
  }
}

export function getGameMobById(id?: number | null): GameMobAsset | null {
  if (id === undefined || id === null || id < 0) return null
  if (mobByIdCache.has(id)) return mobByIdCache.get(id) ?? null

  const fn = getBridge()?.getMobById
  if (typeof fn !== 'function') return null

  try {
    const res = fn(id) ?? null
    mobByIdCache.set(id, res)
    if (res?.inxName) mobByInxCache.set(res.inxName, res)
    return res
  } catch {
    return null
  }
}
