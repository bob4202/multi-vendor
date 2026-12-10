import { cn } from "@/lib/utils"

// A titled block on the order screen: a white panel with the heading inside.
function OrderSection({
  title,
  action,
  children,
  className,
}: {
  title: string
  action?: React.ReactNode
  children: React.ReactNode
  className?: string
}) {
  return (
    <section className={cn("flex flex-col gap-3 rounded-xl bg-card p-4 sm:p-5", className)}>
      <div className="flex items-center justify-between gap-2">
        <h2 className="text-sm font-semibold">{title}</h2>
        {action}
      </div>
      {children}
    </section>
  )
}

export { OrderSection }
