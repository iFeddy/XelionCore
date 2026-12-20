import type { GameItemAsset } from '../../shared/gameAssets'

export interface DayReward {
  day: number
  rewardId: number
  itemInx: string
  label: string
  reward: string
  quantity: number
  icon?: string
  asset?: GameItemAsset | null
  earned: boolean
  claimed: boolean
  claimable: boolean
  todayPending: boolean
  missed: boolean
}

export interface MilestoneReward {
  rewardId: number
  label: string
  requirement: string
  quantity: number
  icon?: string
  asset?: GameItemAsset | null
  unlocked: boolean
  claimed: boolean
  claimable: boolean
}