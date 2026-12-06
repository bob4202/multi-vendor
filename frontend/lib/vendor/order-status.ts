import type { OrderStatus } from "@/types/vendor"

// Presentation for order statuses. Which status can follow which is decided
// by the API (OrderDetail.next_statuses); this only says how to show them.

interface StatusMeta {
  label: string
  // Verb for the button that moves an order *into* this status.
  action: string
  // Tailwind classes for the status badge.
  tone: string
  // Moving into this status ends the order unhappily, so ask first.
  destructive?: boolean
}

export const ORDER_STATUS: Record<OrderStatus, StatusMeta> = {
  pending: {
    label: "New",
    action: "Mark as new",
    tone: "bg-warning/15 text-warning",
  },
  accepted: {
    label: "Accepted",
    action: "Accept",
    tone: "bg-info/10 text-info",
  },
  picking: {
    label: "Picking",
    action: "Start picking",
    tone: "bg-info/10 text-info",
  },
  ready: {
    label: "Ready",
    action: "Mark ready",
    tone: "bg-success/15 text-success",
  },
  out_for_delivery: {
    label: "Out for delivery",
    action: "Send out for delivery",
    tone: "bg-success/15 text-success",
  },
  completed: {
    label: "Completed",
    action: "Complete",
    tone: "bg-muted text-muted-foreground",
  },
  rejected: {
    label: "Rejected",
    action: "Reject",
    tone: "bg-destructive/10 text-destructive",
    destructive: true,
  },
  cancelled: {
    label: "Cancelled",
    action: "Cancel order",
    tone: "bg-muted text-muted-foreground",
    destructive: true,
  },
  no_show: {
    label: "No-show",
    action: "Mark no-show",
    tone: "bg-muted text-muted-foreground",
    destructive: true,
  },
}

// A reason is required to reject, optional (but offered) for the other
// unhappy endings.
export function reasonRequired(status: OrderStatus) {
  return status === "rejected"
}
