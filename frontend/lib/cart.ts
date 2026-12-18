import type { Product } from "@/components/product/product-card"

// Each store gets its own cart, keyed by its address (one address = one
// branch): products are shared across branches but price and availability
// are per branch, so a cart must never carry one store's prices into
// another's.
export function cartStorageKey(store: string) {
  return `cart:${store}`
}

// The full product is snapshotted into the cart item (not just an id) so the
// cart page can render without a product lookup - once there's a backend,
// this is also what makes add-to-cart idempotent to sync from.
export interface CartItem {
  product: Product
  quantity: number
}

// The order this tab is paying for. Its cart is kept until the order page
// sees the order paid, so backing out of the payment page loses nothing.
const PAYING_ORDER_KEY = "paying-order"

export function rememberPayingOrder(orderId: string) {
  try {
    sessionStorage.setItem(PAYING_ORDER_KEY, orderId)
  } catch {
    // storage blocked: the cart just stays until the customer empties it
  }
}

// True once, when orderId is the order this tab's cart was paying for.
export function takePayingOrder(orderId: string) {
  try {
    if (sessionStorage.getItem(PAYING_ORDER_KEY) !== orderId) return false
    sessionStorage.removeItem(PAYING_ORDER_KEY)
    return true
  } catch {
    return false
  }
}
