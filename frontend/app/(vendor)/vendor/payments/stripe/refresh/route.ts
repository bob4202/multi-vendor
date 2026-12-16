import { redirect } from "next/navigation"

import { ApiError } from "@/lib/api-client"
import { requireSession } from "@/lib/vendor/session"
import {
  paymentsPagePath,
  stripeOnboardingUrl,
} from "@/lib/vendor/stripe-onboarding"

// Stripe sends the owner here when a sign-up link expired or was used
// already: get a fresh one and go straight back to Stripe.
export async function GET() {
  const session = await requireSession()
  let url: string
  try {
    url = await stripeOnboardingUrl()
  } catch (err) {
    if (!(err instanceof ApiError)) throw err
    // The page shows the account's state and a button to try again.
    url = paymentsPagePath(session.branches, "failed")
  }
  redirect(url)
}
