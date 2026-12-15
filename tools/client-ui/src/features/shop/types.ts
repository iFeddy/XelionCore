import type { GameItemAsset } from '../../shared/gameAssets'

export type ShopSubTab = 'Todos' | 'Ofertas' | 'Nuevo' | 'Popular' | 'Limitado'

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
}

export interface ResolvedShopItem extends ShopCatalogItem {
  categoryName: string
  asset: GameItemAsset | null
  displayName: string
}

export interface ShopCatalogPayload {
  xelionCoins: number
  slimeCoins: number
  categories: ShopCategory[]
  items: ShopCatalogItem[]
}

export interface ShopBuyResultPayload {
  ok: boolean
  message: string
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
]
