import type { ReactNode } from "react"
import Link from "next/link"
import { CreditCard } from "lucide-react"

import { Price } from "@/components/common/price"

// Taking the money failed (hold expired, card closed): the shopping must
// not leave the shop. The API refuses the handover too; this says why.
// `action` is the retry button, for users who can change the order.
// `paymentsHref` is set when the shop's payment account itself stopped
// working (key revoked): retrying can't help until it's reconnected.
function CaptureFailedAlert({
  amount,
  action,
  paymentsHref,
}: {
  amount: number
  action?: ReactNode
  paymentsHref?: string
}) {
  // Written as instructions, not an error: the app is fine, the shop just
  // needs to know what to do next.
  return (
    <div
      role="alert"
      className="mb-4 flex animate-in flex-col gap-3 rounded-xl border border-destructive/30 bg-card p-4 text-sm fade-in-0 sm:flex-row sm:items-center"
    >
      <div className="flex min-w-0 flex-1 items-start gap-3">
        <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-destructive/10">
          <CreditCard className="size-4 text-destructive" />
        </span>
        <div className="flex min-w-0 flex-col gap-1">
          <p className="font-semibold">Don&apos;t hand this order over yet</p>
          {paymentsHref ? (
            <p className="text-muted-foreground">
              We couldn&apos;t take <Price pence={amount} /> because your card
              payment account stopped working.{" "}
              <Link
                href={paymentsHref}
                className="font-medium text-foreground underline underline-offset-4"
              >
                Reconnect it in Payments
              </Link>
              , then try again.
            </p>
          ) : (
            <p className="text-muted-foreground">
              We couldn&apos;t take <Price pence={amount} /> from the card. Try
              again; if it still fails, call the customer or cancel the order.
            </p>
          )}
        </div>
      </div>
      {action && <div className="shrink-0 sm:ml-auto">{action}</div>}
    </div>
  )
}

export { CaptureFailedAlert }
