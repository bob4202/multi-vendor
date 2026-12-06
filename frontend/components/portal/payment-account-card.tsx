import { TriangleAlert } from "lucide-react"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import {
  Card,
  CardAction,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { formatDateTime } from "@/lib/format"
import type { PaymentAccount } from "@/types/vendor"

export const PROVIDER_LABEL: Record<string, string> = {
  stripe: "Stripe",
  fake: "Test provider",
}

// The vendor's connected payment account. Never the key: only its last 4.
// actions: the owner's buttons (left to the page, which knows permissions).
function PaymentAccountCard({
  account,
  actions,
}: {
  account: PaymentAccount
  actions?: React.ReactNode
}) {
  const invalid = account.status === "invalid"

  return (
    <div className="flex flex-col gap-4">
      {invalid && (
        <Alert variant="destructive">
          <TriangleAlert />
          <AlertTitle>Card payments are off</AlertTitle>
          <AlertDescription>
            Customers can&apos;t place orders until a working key is connected.
          </AlertDescription>
        </Alert>
      )}
      <Card>
        <CardHeader>
          <CardTitle>
            {PROVIDER_LABEL[account.provider] ?? account.provider}
          </CardTitle>
          <CardAction className="flex gap-1.5">
            <Badge variant={account.live ? "default" : "secondary"}>
              {account.live ? "Live" : "Test"}
            </Badge>
            {invalid && <Badge variant="destructive">Invalid</Badge>}
          </CardAction>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 text-sm">
          <dl className="flex flex-col gap-1.5">
            {account.display_name && (
              <div className="flex justify-between gap-4">
                <dt className="text-muted-foreground">Account</dt>
                <dd className="truncate">{account.display_name}</dd>
              </div>
            )}
            <div className="flex justify-between gap-4">
              <dt className="text-muted-foreground">Key</dt>
              <dd className="font-mono">••••••••{account.key_last4}</dd>
            </div>
            <div className="flex justify-between gap-4">
              <dt className="text-muted-foreground">Connected</dt>
              <dd>{formatDateTime(account.connected_at)}</dd>
            </div>
          </dl>
          {invalid && account.last_error && (
            <p className="text-destructive">{account.last_error}</p>
          )}
        </CardContent>
        {actions && (
          <CardFooter className="flex flex-wrap justify-end gap-2">
            {actions}
          </CardFooter>
        )}
      </Card>
    </div>
  )
}

export { PaymentAccountCard }
