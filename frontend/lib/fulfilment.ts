import { formatDateLabel, formatPrice } from "@/lib/format"
import type { BranchInfo } from "@/types/branch"

// Display-side helpers for delivery and collection. They only drive what
// the checkout *shows*; the backend re-checks all of it when the order is
// placed.

export interface OrderDay {
  date: string // "2026-10-12"
  isToday: boolean
}

// Today's date in the branch's timezone, as YYYY-MM-DD ("en-CA" formats
// dates that way).
function todayIn(timezone: string) {
  return new Intl.DateTimeFormat("en-CA", { timeZone: timezone }).format(
    new Date()
  )
}

// Days with a slot still free, from the slots the API offers.
export function slotDays(branch: BranchInfo): OrderDay[] {
  const today = todayIn(branch.timezone)
  const dates = new Set(
    branch.slots.filter((s) => s.available).map((s) => s.date)
  )
  return [...dates].map((date) => ({ date, isToday: date === today }))
}

// "Next slot today, 14:00–15:00"; null when every slot is full or gone.
export function nextSlotLabel(branch: BranchInfo) {
  const slot = branch.slots.find((s) => s.available)
  if (!slot) return null
  const day =
    slot.date === todayIn(branch.timezone)
      ? "today"
      : formatDateLabel(slot.date)
  return `Next slot ${day}, ${slot.start}–${slot.end}`
}

// "e15 1ng" -> "E15". Every UK inward code is 3 characters, so the outward
// code is everything before that.
export function outwardCode(postcode: string) {
  const compact = postcode.replace(/\s+/g, "").toUpperCase()
  return compact.length > 3 ? compact.slice(0, -3) : ""
}

// Shape check only (the backend has the full validation).
export function looksLikePostcode(postcode: string) {
  return /^[A-Z]{1,2}\d[A-Z\d]?\s*\d[A-Z]{2}$/i.test(postcode.trim())
}

export function deliversTo(branch: BranchInfo, postcode: string) {
  return branch.fulfilment.delivery.postcode_prefixes.includes(
    outwardCode(postcode)
  )
}

// Free once the subtotal reaches free_over ("free on orders of £X or more").
export function deliveryFee(branch: BranchInfo, subtotal: number) {
  const { fee, free_over } = branch.fulfilment.delivery
  if (free_over !== null && subtotal >= free_over) return 0
  return fee
}

// "£3.99 · free over £50 · £20 minimum" (nothing for a missing part).
export function deliveryTerms(branch: BranchInfo) {
  const { fee, free_over, min_order } = branch.fulfilment.delivery
  // "£50", not "£50.00", for round thresholds.
  const money = (p: number) => formatPrice(p)?.replace(/\.00$/, "")
  return [
    fee === 0 ? "Free" : money(fee),
    free_over !== null && fee > 0 && `free over ${money(free_over)}`,
    min_order > 0 && `${money(min_order)} minimum`,
  ]
    .filter(Boolean)
    .join(" · ")
}
