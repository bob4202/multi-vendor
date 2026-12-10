import type { LucideIcon } from "lucide-react"

import { cn } from "@/lib/utils"

interface EmptyStateProps {
  icon: LucideIcon
  title: string
  description?: string
  // Usually a Button/link - left to the caller so it can be a Link, a
  // SheetClose, a retry handler, etc.
  action?: React.ReactNode
  className?: string
}

function EmptyState({
  icon: Icon,
  title,
  description,
  action,
  className,
}: EmptyStateProps) {
  return (
    <div
      className={cn(
        "flex animate-in flex-col items-center gap-3 rounded-xl bg-card px-4 py-12 text-center duration-300 fade-in-0",
        className
      )}
    >
      <Icon className="size-8 text-muted-foreground" />
      <div className="flex flex-col gap-1">
        <h2 className="font-semibold">{title}</h2>
        {description && (
          <p className="max-w-sm text-sm text-muted-foreground">
            {description}
          </p>
        )}
      </div>
      {action && <div className="mt-2">{action}</div>}
    </div>
  )
}

export { EmptyState }
