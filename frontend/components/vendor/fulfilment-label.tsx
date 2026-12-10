import { formatDateLabel } from "@/lib/format"
import type { FulfilmentType } from "@/types/vendor"

// "Collection · Wed 14 Oct".
function FulfilmentLabel({
  type,
  date,
  className,
}: {
  type: FulfilmentType
  date: string
  className?: string
}) {
  return (
    <span className={className}>
      {type === "delivery" ? "Delivery" : "Collection"} ·{" "}
      {formatDateLabel(date)}
    </span>
  )
}

export { FulfilmentLabel }
