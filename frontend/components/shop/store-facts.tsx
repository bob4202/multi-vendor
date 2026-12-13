import { Clock, MapPin, Truck } from "lucide-react"

import { deliveryTerms, nextSlotLabel } from "@/lib/fulfilment"
import { cn } from "@/lib/utils"
import type { BranchInfo } from "@/types/branch"

// The few facts a shopper needs before filling a basket: when's the next
// slot, what does delivery cost, where is the shop. Used on the home page,
// the product page and the about page.
function StoreFacts({
  branch,
  showAddress = false,
  className,
}: {
  branch: BranchInfo
  showAddress?: boolean
  className?: string
}) {
  const { collection, delivery } = branch.fulfilment
  const nextSlot = nextSlotLabel(branch)
  const facts: { icon: typeof Truck; text: string }[] = []

  if (collection.enabled || delivery.enabled) {
    facts.push({
      icon: Clock,
      text: nextSlot ?? "No times free right now",
    })
  }
  if (delivery.enabled) {
    facts.push({ icon: Truck, text: `Delivery ${deliveryTerms(branch)}` })
  }
  const { line1, postcode } = branch.address
  if (showAddress && line1) {
    facts.push({
      icon: MapPin,
      text: [line1, postcode].filter(Boolean).join(", "),
    })
  }

  if (facts.length === 0) return null
  return (
    <ul className={cn("flex flex-col gap-2 text-sm", className)}>
      {facts.map(({ icon: Icon, text }) => (
        <li key={text} className="flex items-start gap-2">
          <Icon className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
          <span className="text-pretty">{text}</span>
        </li>
      ))}
    </ul>
  )
}

export { StoreFacts }
