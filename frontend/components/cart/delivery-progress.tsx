import { CircleCheck } from "lucide-react"

import { Price } from "@/components/common/price"
import { cn } from "@/lib/utils"
import type { BranchInfo } from "@/types/branch"

// How far the basket is from the delivery minimum, then from free delivery,
// so neither is a surprise at checkout. Nothing when neither applies.
function DeliveryProgress({
  delivery,
  subtotal,
  className,
}: {
  delivery?: BranchInfo["fulfilment"]["delivery"]
  subtotal: number
  className?: string
}) {
  if (!delivery?.enabled) return null
  const { min_order, free_over, fee } = delivery

  let goal: number
  let message: React.ReactNode
  if (subtotal < min_order) {
    goal = min_order
    message = (
      <>
        Add <Price pence={min_order - subtotal} /> more for delivery (
        <Price pence={min_order} /> minimum)
      </>
    )
  } else if (free_over !== null && fee > 0 && subtotal < free_over) {
    goal = free_over
    message = (
      <>
        <Price pence={free_over - subtotal} /> away from free delivery
      </>
    )
  } else if (free_over !== null && fee > 0) {
    return (
      <p
        className={cn(
          "flex items-center gap-1.5 text-sm font-medium text-success",
          className
        )}
      >
        <CircleCheck className="size-4" />
        You&apos;ve got free delivery
      </p>
    )
  } else {
    return null
  }

  return (
    <div className={cn("flex flex-col gap-1.5", className)}>
      <p className="text-sm">{message}</p>
      <div
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={goal}
        aria-valuenow={subtotal}
        aria-label="Progress towards delivery"
        className="h-1.5 overflow-hidden rounded-full bg-muted"
      >
        <div
          className="h-full rounded-full bg-primary transition-[width] duration-300"
          style={{ width: `${Math.min(100, (subtotal / goal) * 100)}%` }}
        />
      </div>
    </div>
  )
}

export { DeliveryProgress }
