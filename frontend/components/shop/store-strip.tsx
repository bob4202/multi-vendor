import Link from "next/link"
import { Clock, Store, Truck } from "lucide-react"

import { Container } from "@/components/layout/container"
import { formatTime } from "@/lib/format"
import { deliveryTerms, nextOpeningLabel } from "@/lib/fulfilment"
import type { BranchInfo } from "@/types/branch"

// "When do I get it?" answered on every storefront page, in the same spot,
// before anything goes in the basket.
function StoreStrip({ branch }: { branch: BranchInfo }) {
  const { collection, delivery } = branch.fulfilment
  const today = branch.collection_today
  const nextOpen = nextOpeningLabel(branch)

  return (
    <div className="border-y bg-background text-[0.8rem]">
      <Container className="flex h-9 [scrollbar-width:none] items-center gap-x-5 overflow-x-auto whitespace-nowrap">
        {collection.enabled &&
          (today?.accepting ? (
            <span className="inline-flex items-center gap-1.5 font-medium">
              <Store className="size-4 text-muted-foreground" />
              Collect today · order by {formatTime(today.last_order_at)}
            </span>
          ) : (
            <span className="inline-flex items-center gap-1.5">
              <Clock className="size-4 text-muted-foreground" />
              <span className="font-medium">Closed for orders today</span>
              {nextOpen && (
                <span className="text-muted-foreground">· {nextOpen}</span>
              )}
            </span>
          ))}
        {delivery.enabled && (
          <span className="inline-flex items-center gap-1.5">
            <Truck className="size-4 text-muted-foreground" />
            <span className="font-medium">Delivery</span>
            <span className="text-muted-foreground">
              {deliveryTerms(branch)}
            </span>
          </span>
        )}
        <Link
          href="/about"
          className="ml-auto hidden font-medium text-primary underline-offset-4 hover:underline sm:inline"
        >
          Hours &amp; address
        </Link>
      </Container>
    </div>
  )
}

export { StoreStrip }
