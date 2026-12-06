"use client"

import { useCart } from "@/components/cart/cart-provider"
import { DeliveryProgress } from "@/components/cart/delivery-progress"
import { Price } from "@/components/common/price"
import { cn } from "@/lib/utils"
import type { BranchInfo } from "@/types/branch"

interface CartSummaryProps {
  // The branch's delivery terms, for the minimum / free-delivery progress.
  delivery?: BranchInfo["fulfilment"]["delivery"]
  // Checkout / view-basket buttons - the drawer and the basket page want
  // different ones.
  children?: React.ReactNode
  className?: string
}

// A subtotal only: delivery depends on choices made at checkout, so a
// "total" here would be wrong for anyone who has delivery.
function CartSummary({ delivery, children, className }: CartSummaryProps) {
  const { totalItems, totalPrice } = useCart()

  return (
    <div className={cn("flex flex-col gap-3", className)}>
      <DeliveryProgress delivery={delivery} subtotal={totalPrice} />
      <div className="flex flex-col gap-0.5">
        <div className="flex items-baseline justify-between text-base font-semibold">
          <span>
            Subtotal{" "}
            <span className="text-sm font-normal text-muted-foreground">
              ({totalItems} {totalItems === 1 ? "item" : "items"})
            </span>
          </span>
          <Price pence={totalPrice} />
        </div>
        <p className="text-xs text-muted-foreground">
          Delivery, if you choose it, is added at checkout.
        </p>
      </div>
      {children}
    </div>
  )
}

export { CartSummary }
