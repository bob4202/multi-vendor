import Link from "next/link"
import { CreditCard } from "lucide-react"

import { Price } from "@/components/common/price"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { AcceptCountdown } from "@/components/vendor/accept-countdown"
import { CollectByBadge } from "@/components/vendor/collect-by-badge"
import { FulfilmentLabel } from "@/components/vendor/fulfilment-label"
import { OrderStatusBadge } from "@/components/vendor/order-status-badge"
import { PaymentStatusBadge } from "@/components/vendor/payment-status-badge"
import { formatRelative } from "@/lib/format"
import type { OrderSummary } from "@/types/vendor"

const OPEN_STATUSES = new Set([
  "pending",
  "accepted",
  "picking",
  "ready",
  "out_for_delivery",
])

// Whole days an open order is past its collection/delivery date (UK time);
// 0 = not late.
function daysOverdue(order: OrderSummary) {
  if (!OPEN_STATUSES.has(order.status)) return 0
  const today = new Intl.DateTimeFormat("en-CA", {
    timeZone: "Europe/London",
  }).format(new Date())
  const ms =
    Date.parse(`${today}T00:00:00Z`) -
    Date.parse(`${order.fulfilment.date}T00:00:00Z`)
  return Math.max(0, Math.round(ms / 86_400_000))
}

function itemsLabel(count: number) {
  return `${count} item${count === 1 ? "" : "s"}`
}

// Orders as a table from `md`, as tappable cards below it.
function OrderList({
  orders,
  branchId,
}: {
  orders: OrderSummary[]
  branchId: string
}) {
  const href = (o: OrderSummary) => `/vendor/${branchId}/orders/${o.id}`

  return (
    <>
      <ul className="flex flex-col gap-2 md:hidden">
        {orders.map((o) => (
          <li key={o.id}>
            <Link
              href={href(o)}
              className="flex flex-col gap-2 rounded-xl bg-card p-3 transition-colors hover:bg-muted/50 active:bg-muted"
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-base font-semibold">{o.reference}</span>
                <OrderStatusBadge status={o.status} />
              </div>
              <OrderFlags order={o} />
              <div className="flex items-center justify-between gap-2 text-sm">
                <span className="truncate">{o.customer.name}</span>
                <Price pence={o.total} className="font-medium" />
              </div>
              <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                <span className="flex flex-col">
                  <FulfilmentLabel
                    type={o.fulfilment.type}
                    date={o.fulfilment.date}
                  />
                  <Late order={o} />
                </span>
                <span>{itemsLabel(o.item_count)}</span>
              </div>
            </Link>
          </li>
        ))}
      </ul>

      <div className="hidden overflow-hidden rounded-xl bg-card md:block">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="text-xs font-semibold text-muted-foreground">
                Order
              </TableHead>
              <TableHead className="text-xs font-semibold text-muted-foreground">
                Customer
              </TableHead>
              <TableHead className="text-xs font-semibold text-muted-foreground">
                Fulfilment
              </TableHead>
              <TableHead className="text-xs font-semibold text-muted-foreground">
                Status
              </TableHead>
              <TableHead className="text-right text-xs font-semibold text-muted-foreground">
                Total
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {orders.map((o) => (
              <TableRow key={o.id} className="relative active:bg-muted">
                <TableCell>
                  {/* The link's ::after covers the whole row, so any click
                      on it opens the order. */}
                  <Link
                    href={href(o)}
                    className="text-base font-semibold after:absolute after:inset-0"
                  >
                    {o.reference}
                  </Link>
                  <div className="text-xs text-muted-foreground">
                    {formatRelative(o.created_at)}
                  </div>
                </TableCell>
                <TableCell>
                  <div className="font-medium">{o.customer.name}</div>
                  <div className="text-xs text-muted-foreground">
                    {itemsLabel(o.item_count)}
                  </div>
                </TableCell>
                <TableCell>
                  <FulfilmentLabel
                    type={o.fulfilment.type}
                    date={o.fulfilment.date}
                  />
                  <Late order={o} />
                </TableCell>
                <TableCell>
                  <div className="flex flex-col items-start gap-1">
                    <OrderStatusBadge status={o.status} />
                    <OrderFlags order={o} />
                  </div>
                </TableCell>
                <TableCell className="text-right">
                  <Price pence={o.total} className="font-medium tabular-nums" />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </>
  )
}

export { OrderList }

// Past its date: quiet text under the date, not another red flag. Red is
// kept for "Card not charged", the one that means "stop".
function Late({ order }: { order: OrderSummary }) {
  const days = daysOverdue(order)
  if (days === 0) return null
  return (
    <span className="block text-xs text-muted-foreground">
      {days} {days === 1 ? "day" : "days"} late
    </span>
  )
}

// What needs attention on an order: time left to accept, a substitute the
// customer hasn't answered, when a ready order must be collected, a card
// that couldn't be charged, or money given back.
function OrderFlags({ order }: { order: OrderSummary }) {
  const payment = order.payment?.status
  return (
    <>
      {payment === "capture_failed" && (
        <span className="inline-flex items-center gap-1 text-xs font-medium text-destructive">
          <CreditCard className="size-3.5" />
          Card not charged
        </span>
      )}
      {(payment === "partially_refunded" || payment === "refunded") && (
        <PaymentStatusBadge status={payment} />
      )}
      {order.status === "pending" && (
        <AcceptCountdown deadline={order.accept_deadline} />
      )}
      {order.awaiting_customer && (
        <span className="text-xs font-medium text-warning">
          Waiting for customer
        </span>
      )}
      {order.status === "ready" && order.collect_by && (
        <CollectByBadge collectBy={order.collect_by} />
      )}
    </>
  )
}
