import { formatTime } from "@/lib/format"

// The code the customer shows at the counter, big enough to read from a
// phone held up to the till. Once ready, it also says when to collect by.
function CollectionCodeCard({
  code,
  collectBy,
  ready,
}: {
  code: string
  collectBy: string | null
  ready: boolean
}) {
  return (
    <div className="flex flex-col items-center gap-1 rounded-xl bg-card p-6 text-center">
      <p className="text-sm text-muted-foreground">
        Collection code · show at the counter
      </p>
      <p className="font-mono text-5xl font-semibold tracking-[0.3em] tabular-nums">
        {code}
      </p>
      {ready && collectBy && (
        <p className="mt-2 text-sm font-semibold">
          Collect by {formatTime(collectBy)}
        </p>
      )}
    </div>
  )
}

export { CollectionCodeCard }
