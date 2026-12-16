import type { GameItemAsset } from '../../shared/gameAssets'

export type ShopSubTab = 'Todos' | 'Ofertas' | 'Nuevo' | 'Popular' | 'Limitado' | 'SlimeCoins'

export type ShopMode = 'buy' | 'gift'

export type SortOption = 'default' | 'price_asc' | 'price_desc' | 'discount'

export type CurrencyType = 'XelionCoins' | 'SlimeCoins'

export interface ShopCategory {
  id: number
  name: string
  sortOrder: number
  hasBadge: boolean
}

export interface ShopCatalogItem {
  id: number
  categoryId: number
  goodsNo: number
  itemInx: string
  quantity: number
  tags: string[]
  priceXelionCoins: number
  originalPriceXelionCoins: number
  priceSlimeCoins: number
  originalPriceSlimeCoins: number
  discountPct: number
  isNew: boolean
  imagePath: string
  stock: number
  maxPerAccount: number
  sortOrder: number
  salesCount?: number
}

export interface ResolvedShopItem extends ShopCatalogItem {
  categoryName: string
  asset: GameItemAsset | null
  displayName: string
  popularRank?: number
}

export interface ShopCatalogPayload {
  xelionCoins: number
  slimeCoins: number
  categories: ShopCategory[]
  items: ShopCatalogItem[]
}

export interface ShopGiftRecipient {
  found: boolean
  charName: string
  level: number
  classId: number
  className: string
  message?: string
  highlight?: string
}

export interface ShopHistoryEntry {
  id: number
  itemInx: string
  quantity: number
  currency: CurrencyType | string
  pricePaid: number
  balanceAfter: number
  mode: ShopMode | string
  targetCharName: string
  createdAt: string
}

export interface ShopHistoryPayload {
  entries: ShopHistoryEntry[]
}

export interface ShopLimitedItem {
  key: number
  itemId: number
  location: string
  startDate: string
  endDate: string
  expired: boolean
}

export interface ShopLimitedItemsPayload {
  items: ShopLimitedItem[]
}

export interface ShopBuyResultPayload {
  ok: boolean
  message: string
  highlight?: string
  shopItemId?: number
  goodsNo?: number
  xelionCoins?: number
  slimeCoins?: number
  stock?: number
}

export const SHOP_SUB_TABS: { id: ShopSubTab; label: string }[] = [
  { id: 'Todos', label: 'Todos' },
  { id: 'Ofertas', label: 'Ofertas' },
  { id: 'Nuevo', label: 'Nuevo' },
  { id: 'Popular', label: 'Popular' },
  { id: 'Limitado', label: 'Limitado' },
  { id: 'SlimeCoins', label: 'Solo SlimeCoins' },
]

export function formatCoins(value: number): string {
  const num = Number.isFinite(value) ? Math.trunc(value) : 0
  const sign = num < 0 ? '-' : ''
  return sign + String(Math.abs(num)).replace(/\B(?=(\d{3})+(?!\d))/g, '.')
}
