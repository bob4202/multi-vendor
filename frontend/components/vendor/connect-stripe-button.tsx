"use client"

import { useTransition } from "react"
import { Loader2 } from "lucide-react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { startStripeOnboardingAction } from "@/lib/vendor/actions"

// Sends the owner to Stripe's own sign-up pages (Stripe Connect). Owner
// only: the page hides it, the API enforces it. Stripe brings them back to
// /vendor/payments/stripe/return.
function ConnectStripeButton({
  label = "Connect with Stripe",
  variant = "default",
}: {
  label?: string
  variant?: "default" | "outline"
}) {
  const [pending, startTransition] = useTransition()

  function connect() {
    startTransition(async () => {
      const res = await startStripeOnboardingAction()
      if (res.ok) window.location.assign(res.data)
      else toast.error(res.error)
    })
  }

  return (
    <Button variant={variant} disabled={pending} onClick={connect}>
      {pending && <Loader2 className="animate-spin" />}
      {pending ? "Opening Stripe…" : label}
    </Button>
  )
}

export { ConnectStripeButton }
