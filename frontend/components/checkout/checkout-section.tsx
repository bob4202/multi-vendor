"use client"

import { useState } from "react"
import { Check } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { cn } from "@/lib/utils"

interface CheckoutSectionProps {
  step: number
  title: string
  description?: React.ReactNode
  // Already answered (e.g. a signed-in customer's details): start folded to
  // this one-line summary with a "Change" button, so checkout only shows
  // what's left to do.
  summary?: React.ReactNode
  // Unfold regardless, e.g. when a field inside has an error.
  forceOpen?: boolean
  className?: string
  children: React.ReactNode
}

// One numbered block of the checkout form ("1 How would you like it?").
function CheckoutSection({
  step,
  title,
  description,
  summary,
  forceOpen = false,
  className,
  children,
}: CheckoutSectionProps) {
  const [editing, setEditing] = useState(false)
  const folded = !!summary && !editing && !forceOpen

  return (
    <Card className={cn("animate-in duration-300 fade-in-0", className)}>
      <CardContent className="flex flex-col gap-4">
        <div className="flex items-start gap-3">
          <span
            className={cn(
              "flex size-6 shrink-0 items-center justify-center rounded-full text-xs font-semibold",
              folded
                ? "bg-success/15 text-success"
                : "bg-primary text-primary-foreground"
            )}
          >
            {folded ? <Check className="size-3.5" /> : step}
          </span>
          <div className="flex min-w-0 flex-1 flex-col gap-0.5">
            <h2 className="font-semibold">{title}</h2>
            {folded ? (
              <p className="truncate text-sm text-muted-foreground">
                {summary}
              </p>
            ) : (
              description && (
                <p className="text-sm text-muted-foreground">{description}</p>
              )
            )}
          </div>
          {folded && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="-my-1 shrink-0"
              onClick={() => setEditing(true)}
            >
              Change
            </Button>
          )}
        </div>
        {/* Kept mounted while folded, so the fields still submit. */}
        <div className={folded ? "hidden" : "flex flex-col gap-4"}>
          {children}
        </div>
      </CardContent>
    </Card>
  )
}

export { CheckoutSection }
