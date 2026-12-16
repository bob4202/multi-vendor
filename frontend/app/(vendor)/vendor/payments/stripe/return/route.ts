import { redirect } from "next/navigation"

import { requireSession } from "@/lib/vendor/session"
import { paymentsPagePath } from "@/lib/vendor/stripe-onboarding"

// Stripe sends the owner here after its sign-up pages. Coming back proves
// nothing (they may not have finished): the page shows what the API says,
// and the API only turns payments on when Stripe confirms.
export async function GET() {
  const session = await requireSession()
  redirect(paymentsPagePath(session.branches, "returned"))
}
