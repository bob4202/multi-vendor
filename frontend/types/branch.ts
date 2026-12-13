// GET /v1/store/branch - see README "Store info".
export interface OpeningHour {
  day: number // ISO: 1 = Monday ... 7 = Sunday
  open: string // "09:00"
  close: string // "20:00"
}

export interface Closure {
  date: string // "2026-12-25"
  closed: boolean
  open: string | null
  close: string | null
  note: string | null
}

export interface BranchInfo {
  name: string
  phone: string
  email: string | null
  timezone: string
  address: {
    line1: string | null
    line2: string | null
    city: string | null
    postcode: string | null
  }
  fulfilment: {
    collection: { enabled: boolean }
    delivery: {
      enabled: boolean
      fee: number // pence
      free_over: number | null // pence; null = no free-delivery threshold
      min_order: number // pence
      postcode_prefixes: string[]
    }
  }
  opening_hours: OpeningHour[]
  closures: Closure[]
  // One-hour slots open for orders, now through today + 5, in date then
  // start order (branch-local "HH:MM"). available = false: full.
  slots: { date: string; start: string; end: string; available: boolean }[]
  // Card is the only way to pay: false = checkout is closed.
  payments: { enabled: boolean }
}
