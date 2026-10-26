// API の JSON の形（docs/api-design.md 4.1）。

export type Gender = 'male' | 'female' | 'other' | 'unspecified'

export type NotificationFrequency = 'off' | 'weekly' | 'daily' | 'on_rank_in'

/** 自分のプロフィール（GET /api/users/me の "user"） */
export type Me = {
  id: string
  displayName: string
  avatarUrl: string | null
  bio: string
  heightCm: number | null
  gender: Gender
  notificationFrequency: NotificationFrequency
  demandOptOut: boolean
  onboarded: boolean
  createdAt: string
}

export type UserResponse = { user: Me }
