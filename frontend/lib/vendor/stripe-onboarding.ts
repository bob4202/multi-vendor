import "server-only"

import { ApiError } from "@/lib/api-client"
import { vendorAPI } from "@/lib/vendor/api"

// Stripe Connect sign-up (MV-101). Stripe sends the owner back to
// /vendor/payments/stripe/return (or /refresh when the link expired); the
// API builds those URLs from PORTAL_BASE_URL. The account is the vendor's,
// so any branch's Payments page shows it.
export function paymentsPagePath(branches: { id: string }[], note: string) {
  return branches[0]
    ? `/vendor/${branches[0].id}/payments?stripe=${note}`
    : "/vendor"
}

// Where the API's sign-up link may send the owner: a https Stripe address,
// or (the fake provider, locally) straight to our own return page. Nothing
// else, so a bad API answer can't send the owner to another site.
const RETURN_PATH = "/vendor/payments/stripe/return"

export function isSignUpUrl(raw: string): boolean {
  if (raw === RETURN_PATH) return true
  try {
    const url = new URL(raw)
    return (
      url.protocol === "https:" &&
      (url.hostname === "stripe.com" || url.hostname.endsWith(".stripe.com"))
    )
  } catch {
    return false
  }
}

// A fresh sign-up link for the signed-in owner's vendor.
export async function stripeOnboardingUrl(): Promise<string> {
  const { url } = await vendorAPI.startStripeOnboarding()
  if (!isSignUpUrl(url)) {
    console.error("stripe onboarding: the API returned a non-Stripe address")
    throw new ApiError(502, "Couldn't open Stripe. Try again in a moment.")
  }
  return url
}
