import { formatSlot } from "@/lib/format"
import type { OrderFulfilment } from "@/types/order"

// "Collection · Wed 14 Oct, 10:00–11:00".
function FulfilmentLabel({
  fulfilment: { type, date, slot },
  className,
}: {
  fulfilment: OrderFulfilment
  className?: string
}) {
  return (
    <span className={className}>
      {type === "delivery" ? "Delivery" : "Collection"} ·{" "}
      {/* The day and hour stay on one line when the cell wraps. */}
      <span className="whitespace-nowrap tabular-nums">
        {formatSlot(date, slot)}
      </span>
    </span>
  )
}

export { FulfilmentLabel }
