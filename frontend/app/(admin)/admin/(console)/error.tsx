"use client"

import { useEffect } from "react"
import { CircleAlert } from "lucide-react"

import { EmptyState } from "@/components/common/empty-state"
import { Button } from "@/components/ui/button"

export default function AdminError({
  error,
  retry,
}: {
  error: Error & { digest?: string }
  retry: () => void
}) {
  useEffect(() => {
    console.error(error)
  }, [error])

  // Admins are the ones who report bugs: give them something to quote.
  return (
    <EmptyState
      icon={CircleAlert}
      title="This page couldn't load"
      description="Something went wrong. Try again, and if it keeps happening, send the reference below to the developers."
      action={
        <div className="flex flex-col items-center gap-3">
          <Button onClick={() => retry()}>Try again</Button>
          {(error.digest || error.message) && (
            <details className="max-w-md text-left text-xs text-muted-foreground">
              <summary className="cursor-pointer text-center">Details</summary>
              <p className="mt-2 font-mono break-all select-all">
                {error.digest ? `Ref ${error.digest}` : null}
                {error.digest && error.message ? " · " : null}
                {error.message}
              </p>
            </details>
          )}
        </div>
      }
    />
  )
}
