import { Countdown } from "@/components/order/countdown"
import { formatDateLabel, formatTime } from "@/lib/format"
import { cn } from "@/lib/utils"

// "Accept within 4:32" on a new order. When the time runs out the API
// cancels it automatically (ORDER_ACCEPT_TIMEOUT_MINUTES), so staff can see
// how urgent each new order is. A scheduled order isn't urgent: it only
// has to be accepted before its slot, so it gets a plain "Accept before".
function AcceptCountdown({
  deadline,
  scheduled,
  className,
}: {
  deadline: string
  scheduled: boolean
  className?: string
}) {
  if (scheduled) {
    const day = new Intl.DateTimeFormat("en-CA", {
      timeZone: "Europe/London",
    }).format(new Date(deadline))
    return (
      <span className={cn("text-xs text-muted-foreground", className)}>
        Accept before {formatDateLabel(day)}, {formatTime(deadline)}
      </span>
    )
  }
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 text-xs font-medium text-warning",
        className
      )}
    >
      Accept within <Countdown to={deadline} expiredLabel="time's up" />
    </span>
  )
}

export { AcceptCountdown }
