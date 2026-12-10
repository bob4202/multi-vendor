"use client"

import { useState } from "react"
import { Plus, ShoppingCart } from "lucide-react"

import { useCart } from "@/components/cart/cart-provider"
import { QuantityStepper } from "@/components/cart/quantity-stepper"
import type { Product } from "@/components/product/product-card"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

interface AddToCartButtonProps {
  product: Product
  size?: "sm" | "default" | "lg"
  // Cards use "outline", so a grid of them doesn't compete with the page's
  // one main action.
  variant?: "default" | "outline"
  // Open the cart drawer on the first add. Off on the grid (opening a drawer
  // per card would interrupt browsing - the header badge bumps instead), on
  // for the product page on desktop where adding is the end of the journey.
  // Phones don't use the drawer (see NavCart and ProductPurchaseBar).
  openCartOnAdd?: boolean
  // Short "Add" label for narrow places (product cards).
  compact?: boolean
  // Product page: choose how many before the first add.
  pickQuantity?: boolean
  className?: string
}

// Reused as-is on the product card (grid) and the product detail page: shows
// "Add to Cart" while the product isn't in the cart, then swaps to a
// quantity stepper once it is. `stopPropagation` on every control matters on
// the grid, where this sits on top of a card that's a full-bleed link to the
// product page.
function AddToCartButton({
  product,
  size = "default",
  variant = "default",
  openCartOnAdd = false,
  compact = false,
  pickQuantity = false,
  className,
}: AddToCartButtonProps) {
  const { getQuantity, addItem, setQuantity, setOpen } = useCart()
  const quantity = getQuantity(product.id)
  const [picked, setPicked] = useState(1)

  if (quantity === 0) {
    const button = (
      <Button
        type="button"
        size={compact ? "icon" : size}
        variant={compact ? "default" : variant}
        aria-label={
          compact ? `Add ${product.name ?? "item"} to basket` : undefined
        }
        className={cn(compact ? "size-9 rounded-full" : "gap-1.5", className)}
        onClick={(event) => {
          event.stopPropagation()
          addItem(product, pickQuantity ? picked : 1)
          if (openCartOnAdd) setOpen(true)
        }}
      >
        {compact ? <Plus className="size-5" /> : <ShoppingCart />}
        {!compact && "Add to basket"}
      </Button>
    )
    if (!pickQuantity) return button
    return (
      <div className="flex items-center gap-2">
        <QuantityStepper
          value={picked}
          onChange={setPicked}
          min={1}
          className={size === "lg" ? "h-12" : undefined}
        />
        {button}
      </div>
    )
  }

  return (
    <div
      className={cn("animate-in duration-150 fade-in-0 zoom-in-95", className)}
      onClick={(event) => event.stopPropagation()}
    >
      <QuantityStepper
        size={size === "sm" ? "sm" : "default"}
        value={quantity}
        onChange={(next) => setQuantity(product.id, next)}
        className={cn(size === "lg" && "h-12", compact && "h-9")}
      />
    </div>
  )
}

export { AddToCartButton }
