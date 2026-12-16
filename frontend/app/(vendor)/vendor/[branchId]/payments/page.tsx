import type { Metadata } from "next"
import { notFound } from "next/navigation"
import { CreditCard, Lock } from "lucide-react"

import { EmptyState } from "@/components/common/empty-state"
import { PageHeader } from "@/components/common/page-header"
import { PaymentAccountCard } from "@/components/portal/payment-account-card"
import { AutoRefresh } from "@/components/vendor/auto-refresh"
import { ConnectStripeButton } from "@/components/vendor/connect-stripe-button"
import { DisconnectPaymentButton } from "@/components/vendor/disconnect-payment-button"
import { vendorAPI } from "@/lib/vendor/api"
import { requireBranch } from "@/lib/vendor/session"
import type { PaymentAccount } from "@/types/vendor"

export const metadata: Metadata = { title: "Payments" }

export default async function PaymentsPage({
  params,
  searchParams,
}: {
  params: Promise<{ branchId: string }>
  searchParams: Promise<{ stripe?: string }>
}) {
  const { branchId } = await params
  const { stripe } = await searchParams
  // branchId is only for the portal layout: the account is the vendor's.
  const { session } = await requireBranch(branchId)
  // Staff: a clean 404 instead of the API's 403. The API still enforces it.
  if (!session.permissions.view_payments) notFound()

  const account = await vendorAPI.getPaymentAccount()
  const canManage = session.permissions.manage_payments
  // Back from Stripe but not confirmed yet: Stripe's event usually follows
  // within a minute, so check again until it does.
  const waiting = stripe === "returned" && account?.status === "connecting"

  return (
    <div className="flex w-full max-w-3xl flex-col gap-4">
      <PageHeader
        className="mb-2"
        title="Payments"
        description="How customers pay. One Stripe account for all your branches."
      />
      {waiting && <AutoRefresh intervalMs={10_000} />}
      {!canManage && (
        <p className="flex items-center gap-2 rounded-lg bg-muted px-3 py-2 text-sm text-muted-foreground">
          <Lock className="size-4" />
          Only the owner can connect or change the payment account.
        </p>
      )}
      {waiting && (
        <p className="text-sm text-muted-foreground">
          Stripe is checking your details. This page updates by itself when
          card payments are on.
        </p>
      )}
      {stripe === "failed" && (
        <p className="text-sm text-muted-foreground">
          Couldn&apos;t open Stripe just now. Try again in a moment.
        </p>
      )}
      {account ? (
        <PaymentAccountCard
          account={account}
          actions={canManage && <OwnerActions account={account} />}
        />
      ) : (
        <EmptyState
          className="rounded-xl bg-card"
          icon={CreditCard}
          title="Card payments aren't set up"
          description="Customers pay by card only, so online orders are off until you connect Stripe."
          action={canManage && <ConnectStripeButton />}
        />
      )}
    </div>
  )
}

// What the owner can do in each state. Disconnect only turns off an account
// that's on or broken; a sign-up still in progress has nothing to turn off.
function OwnerActions({ account }: { account: PaymentAccount }) {
  if (account.kind === "connect" && account.status === "connecting") {
    return <ConnectStripeButton label="Continue setup" />
  }
  return (
    <>
      <DisconnectPaymentButton />
      {account.status === "invalid" ? (
        <ConnectStripeButton label="Reconnect Stripe" />
      ) : (
        account.kind === "key" && (
          <ConnectStripeButton label="Switch to Stripe Connect" variant="outline" />
        )
      )}
    </>
  )
}
