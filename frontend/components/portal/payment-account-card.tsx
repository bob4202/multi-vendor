import { TriangleAlert } from "lucide-react"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { formatDateTime } from "@/lib/format"
import type { PaymentAccount } from "@/types/vendor"

export const PROVIDER_LABEL: Record<string, string> = {
  stripe: "Stripe",
  fake: "Test provider",
}

// The vendor's payment account. Shared by the vendor portal and the admin
// side (read-only there). Never a key: an old pasted key shows its last 4.
// actions: the owner's buttons (left to the page, which knows permissions).
function PaymentAccountCard({
  account,
  actions,
}: {
  account: PaymentAccount
  actions?: React.ReactNode
}) {
  const invalid = account.status === "invalid"
  const settingUp = account.status === "connecting"

  return (
    <div className="flex flex-col gap-4">
      {invalid && (
        <Alert variant="destructive">
          <TriangleAlert />
          <AlertTitle>Card payments are off</AlertTitle>
          <AlertDescription>
            Customers can&apos;t place orders until card payments are
            reconnected.
          </AlertDescription>
        </Alert>
      )}
      <div className="flex flex-col gap-3 rounded-xl bg-card p-4">
        <div className="flex items-center justify-between gap-2">
          <h3 className="font-semibold">
            {PROVIDER_LABEL[account.provider] ?? account.provider}
          </h3>
          <div className="flex gap-1.5">
            {settingUp ? (
              <Badge variant="secondary">Setting up</Badge>
            ) : (
              <Badge variant={account.live ? "default" : "secondary"}>
                {account.live ? "Live" : "Test"}
              </Badge>
            )}
            {invalid && <Badge variant="destructive">Off</Badge>}
          </div>
        </div>
        <div className="flex flex-col gap-3 text-sm">
          {settingUp && (
            <p className="text-muted-foreground">
              Finish Stripe&apos;s sign-up to turn on card payments. Until
              then, customers can&apos;t place orders.
            </p>
          )}
          <dl className="flex flex-col gap-1.5">
            {account.display_name && (
              <div className="flex justify-between gap-4">
                <dt className="text-muted-foreground">Account</dt>
                <dd className="truncate">{account.display_name}</dd>
              </div>
            )}
            {account.key_last4 && (
              <div className="flex justify-between gap-4">
                <dt className="text-muted-foreground">Key</dt>
                <dd className="font-mono">••••••••{account.key_last4}</dd>
              </div>
            )}
            <div className="flex justify-between gap-4">
              <dt className="text-muted-foreground">
                {settingUp ? "Started" : "Connected"}
              </dt>
              <dd>{formatDateTime(account.connected_at)}</dd>
            </div>
          </dl>
          {invalid && account.last_error && (
            <p className="text-destructive">{account.last_error}</p>
          )}
        </div>
        {actions && (
          <div className="flex flex-wrap justify-end gap-2">{actions}</div>
        )}
      </div>
    </div>
  )
}

export { PaymentAccountCard }
