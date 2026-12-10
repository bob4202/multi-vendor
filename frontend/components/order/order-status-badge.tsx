import { Badge } from "@/components/ui/badge"
import { ORDER_STATUS, timedOut } from "@/lib/order-status"
import { cn } from "@/lib/utils"
import type { Order } from "@/types/order"

const TONE_CLASS = {
  waiting: "border-transparent bg-muted text-warning",
  good: "",
  bad: "border-transparent bg-muted text-destructive",
  neutral: "",
} as const

function OrderStatusBadge({
  order,
  className,
}: {
  order: Pick<Order, "status" | "rejection_reason">
  className?: string
}) {
  const { label, tone } = ORDER_STATUS[order.status]
  return (
    <Badge
      variant="outline"
      className={cn("rounded-full", TONE_CLASS[tone], className)}
    >
      {tone === "waiting" && (
        <span className="size-1.5 animate-pulse rounded-full bg-current" />
      )}
      {timedOut(order) ? "Timed out" : label}
    </Badge>
  )
}

export { OrderStatusBadge }
