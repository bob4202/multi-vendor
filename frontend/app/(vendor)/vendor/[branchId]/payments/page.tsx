import type { Metadata } from "next"
import { notFound } from "next/navigation"
import { CreditCard, Lock } from "lucide-react"

import { EmptyState } from "@/components/common/empty-state"
import { PageHeader } from "@/components/common/page-header"
import { ConnectPaymentDialog } from "@/components/vendor/connect-payment-dialog"
import { DisconnectPaymentButton } from "@/components/vendor/disconnect-payment-button"
import {
  PaymentAccountCard,
  PROVIDER_LABEL,
} from "@/components/portal/payment-account-card"
import { vendorAPI } from "@/lib/vendor/api"
import { requireBranch } from "@/lib/vendor/session"

export const metadata: Metadata = { title: "Payments" }

// The API refuses providers it hasn't enabled; "fake" is only for local runs.
const PROVIDERS = [
  "stripe",
  ...(process.env.NODE_ENV === "production" ? [] : ["fake"]),
].map((p) => ({ value: p, label: PROVIDER_LABEL[p] }))

export default async function PaymentsPage({
  params,
}: {
  params: Promise<{ branchId: string }>
}) {
  const { branchId } = await params
  // branchId is only for the portal layout: the account is the vendor's.
  const { session } = await requireBranch(branchId)
  // Staff: a clean 404 instead of the API's 403. The API still enforces it.
  if (!session.permissions.view_payments) notFound()

  const account = await vendorAPI.getPaymentAccount()
  const canManage = session.permissions.manage_payments

  return (
    <div className="flex w-full max-w-3xl flex-col gap-4">
      <PageHeader
        className="mb-2"
        title="Payments"
        description="How customers pay. One account for all your branches."
      />
      {!canManage && (
        <p className="flex items-center gap-2 rounded-lg bg-muted px-3 py-2 text-sm text-muted-foreground">
          <Lock className="size-4" />
          Only the owner can connect or change the payment account.
        </p>
      )}
      {account ? (
        <PaymentAccountCard
          account={account}
          actions={
            canManage && (
              <>
                <DisconnectPaymentButton />
                <ConnectPaymentDialog providers={PROVIDERS} replacing />
              </>
            )
          }
        />
      ) : (
        <EmptyState
          className="rounded-xl bg-card"
          icon={CreditCard}
          title="Card payments aren't set up"
          description="Customers pay by card only, so online orders are off until a key is connected."
          action={
            canManage && (
              <ConnectPaymentDialog providers={PROVIDERS} replacing={false} />
            )
          }
        />
      )}
    </div>
  )
}
