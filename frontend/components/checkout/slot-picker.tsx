"use client"

import { cn } from "@/lib/utils"
import type { BranchInfo } from "@/types/branch"

interface SlotPickerProps {
  slots: BranchInfo["slots"] // one day's slots
  value: string // the chosen slot's start, "10:00"
  onChange: (start: string) => void
  // The most slots any offered day has: the grid keeps room for that many
  // rows, so switching days doesn't make the page jump.
  maxSlots?: number
  name?: string
  error?: string
}

// One-hour slots for a day as pills ("10:00–11:00"). Full slots stay in
// place, disabled, so the day's shape doesn't jump around.
function SlotPicker({
  slots,
  value,
  onChange,
  maxSlots = slots.length,
  name = "fulfilment_slot",
  error,
}: SlotPickerProps) {
  return (
    <div className="flex flex-col gap-2">
      <div
        role="radiogroup"
        aria-label="Time"
        aria-invalid={!!error}
        // Rows of 2.75rem pills with 0.5rem gaps, for 2 columns then 3.
        style={
          {
            "--rows-2": Math.ceil(maxSlots / 2),
            "--rows-3": Math.ceil(maxSlots / 3),
          } as React.CSSProperties
        }
        className="grid min-h-[calc(var(--rows)*3.25rem-0.5rem)] grid-cols-2 content-start gap-2 [--rows:var(--rows-2)] sm:grid-cols-3 sm:[--rows:var(--rows-3)]"
      >
        {slots.map((slot) => {
          const selected = slot.start === value
          return (
            <button
              key={slot.start}
              type="button"
              role="radio"
              aria-checked={selected}
              disabled={!slot.available}
              onClick={() => onChange(slot.start)}
              className={cn(
                "flex h-11 flex-col items-center justify-center rounded-full px-3 text-sm leading-tight font-medium tabular-nums transition-colors outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
                selected
                  ? "bg-primary text-primary-foreground"
                  : "bg-muted hover:bg-muted/70",
                "disabled:cursor-not-allowed disabled:font-normal disabled:text-muted-foreground disabled:hover:bg-muted"
              )}
            >
              <span>
                {slot.start}–{slot.end}
              </span>
              {/* A second line, so a full slot is the same size as the rest. */}
              {!slot.available && <span className="text-xs">Full</span>}
            </button>
          )
        })}
      </div>
      <input type="hidden" name={name} value={value} />
      {error && <p className="text-xs text-destructive">{error}</p>}
    </div>
  )
}

export { SlotPicker }
