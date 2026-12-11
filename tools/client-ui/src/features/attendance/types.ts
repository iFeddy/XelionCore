export interface DayReward {
  day: number
  rewardId: number
  label: string
  reward: string
  quantity: number
  icon?: string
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
  icon?: string
  unlocked: boolean
  claimed: boolean
  claimable: boolean
}