import type { GameItemAsset } from '../../shared/gameAssets'

export type SidebarCategory =
  | 'Destacados'
  | 'Cosméticos'
  | 'Monturas'
  | 'Consumibles'
  | 'Paquetes'
  | 'Mejoras'
  | 'Especiales'

export type ShopSubTab = 'Todos' | 'Ofertas' | 'Nuevo' | 'Popular' | 'Limitado'

export type ShopMode = 'buy' | 'gift'

export type SortOption = 'default' | 'price_asc' | 'price_desc' | 'discount'

export type CurrencyType = 'xc' | 'gold'

export interface ShopCatalogEntry {
  id: number
  itemInx: string
  quantity: number
  category: SidebarCategory
  tags: Exclude<ShopSubTab, 'Todos'>[]
  xcPrice: number
  originalXcPrice?: number
  goldPrice?: number
  discountPercent?: number
  isNew?: boolean
  featured?: boolean
}

export interface ResolvedShopItem extends ShopCatalogEntry {
  asset: GameItemAsset | null
  displayName: string
}

export const SIDEBAR_CATEGORIES: { id: SidebarCategory; label: string; hasBadge?: boolean }[] = [
  { id: 'Destacados', label: 'Destacados' },
  { id: 'Cosméticos', label: 'Cosméticos', hasBadge: true },
  { id: 'Monturas', label: 'Monturas' },
  { id: 'Consumibles', label: 'Consumibles' },
  { id: 'Paquetes', label: 'Paquetes', hasBadge: true },
  { id: 'Mejoras', label: 'Mejoras' },
  { id: 'Especiales', label: 'Especiales' },
]

export const SHOP_SUB_TABS: { id: ShopSubTab; label: string; hasBadge?: boolean }[] = [
  { id: 'Todos', label: 'Todos' },
  { id: 'Ofertas', label: 'Ofertas', hasBadge: true },
  { id: 'Nuevo', label: 'Nuevo', hasBadge: true },
  { id: 'Popular', label: 'Popular' },
  { id: 'Limitado', label: 'Limitado', hasBadge: true },
]

// Catálogo inicial usando InxNames reales de ItemInfo.shn / ItemViewInfo.shn
export const MOCK_SHOP_CATALOG: ShopCatalogEntry[] = [
  {
    id: 1001,
    itemInx: 'Attend_Day_28',
    quantity: 1,
    category: 'Destacados',
    tags: ['Ofertas', 'Nuevo', 'Limitado'],
    xcPrice: 1200,
    originalXcPrice: 2000,
    goldPrice: 4800,
    discountPercent: 40,
    isNew: true,
    featured: true,
  },
  {
    id: 1002,
    itemInx: 'Attend_Week_3',
    quantity: 1,
    category: 'Paquetes',
    tags: ['Ofertas', 'Nuevo'],
    xcPrice: 540,
    originalXcPrice: 1800,
    goldPrice: 2200,
    discountPercent: 70,
    isNew: true,
    featured: true,
  },
  {
    id: 1003,
    itemInx: 'FlyStone',
    quantity: 5,
    category: 'Especiales',
    tags: ['Ofertas', 'Popular'],
    xcPrice: 440,
    originalXcPrice: 500,
    goldPrice: 1500,
    discountPercent: 12,
    featured: true,
  },
  {
    id: 1004,
    itemInx: 'Attend_Week_2',
    quantity: 1,
    category: 'Paquetes',
    tags: ['Nuevo', 'Popular'],
    xcPrice: 780,
    originalXcPrice: 980,
    goldPrice: 3100,
    discountPercent: 20,
    featured: true,
  },
  {
    id: 1005,
    itemInx: 'BestHighHpPotion',
    quantity: 50,
    category: 'Consumibles',
    tags: ['Popular'],
    xcPrice: 250,
    goldPrice: 900,
  },
  {
    id: 1006,
    itemInx: 'HighHpPotion',
    quantity: 50,
    category: 'Consumibles',
    tags: ['Popular'],
    xcPrice: 180,
    goldPrice: 650,
  },
  {
    id: 1007,
    itemInx: 'Attend_Week_1',
    quantity: 1,
    category: 'Destacados',
    tags: ['Limitado'],
    xcPrice: 650,
    goldPrice: 2400,
  },
  {
    id: 1008,
    itemInx: 'BestLowSpPotion',
    quantity: 50,
    category: 'Consumibles',
    tags: ['Popular'],
    xcPrice: 150,
    goldPrice: 500,
  },
]
