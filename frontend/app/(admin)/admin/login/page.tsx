import type { Metadata } from "next"
import { redirect } from "next/navigation"

import { LoginForm } from "@/components/portal/login-form"
import { adminLoginAction } from "@/lib/admin/actions"
import { safeAdminRedirect } from "@/lib/admin/constants"
import { getAdmin } from "@/lib/admin/session"

export const metadata: Metadata = { title: "Sign in" }

type Props = {
  searchParams: Promise<{ next?: string; expired?: string }>
}

export default async function AdminLoginPage({ searchParams }: Props) {
  const { next, expired } = await searchParams

  if (await getAdmin()) {
    redirect(safeAdminRedirect(next))
  }

  return (
    <div className="flex min-h-svh items-center justify-center px-4 py-12">
      <div className="flex w-full max-w-sm flex-col gap-5 rounded-xl bg-card p-6">
        <h1 className="text-2xl font-semibold">Grocery Shop admin</h1>
        <LoginForm
          action={adminLoginAction}
          next={next}
          notice={
            expired
              ? "Your session has ended. Please sign in again."
              : undefined
          }
        />
      </div>
    </div>
  )
}
