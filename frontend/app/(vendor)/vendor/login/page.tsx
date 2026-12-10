import type { Metadata } from "next"
import { redirect } from "next/navigation"

import { LoginForm } from "@/components/portal/login-form"
import { loginAction } from "@/lib/vendor/actions"
import { safeVendorRedirect } from "@/lib/vendor/constants"
import { getSession } from "@/lib/vendor/session"

export const metadata: Metadata = { title: "Sign in" }

type Props = {
  searchParams: Promise<{ next?: string; expired?: string }>
}

export default async function VendorLoginPage({ searchParams }: Props) {
  const { next, expired } = await searchParams

  // Already signed in (and the session is still valid): skip the form.
  if (await getSession()) {
    redirect(safeVendorRedirect(next))
  }

  return (
    <div className="flex min-h-svh items-center justify-center px-4 py-12">
      <div className="flex w-full max-w-sm animate-in flex-col gap-5 rounded-xl bg-card p-6 duration-300 fade-in-0 zoom-in-95">
        <h1 className="text-2xl font-semibold">Grocery Shop vendor portal</h1>
        <div>
          <LoginForm
            action={loginAction}
            next={next}
            notice={
              expired
                ? "Your session has ended. Please sign in again."
                : undefined
            }
          />
        </div>
      </div>
    </div>
  )
}
