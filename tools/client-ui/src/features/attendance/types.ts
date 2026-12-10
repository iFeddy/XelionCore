export interface DayReward {
  day: number
  label: string
  reward: string
  icon?: string
  claimed: boolean
  claimable?: boolean
  missed?: boolean
}