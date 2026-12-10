import Link from "next/link"
import { ChevronRight } from "lucide-react"

// Heading for a storefront row, with an optional "See all" link.
function SectionHeader({
  title,
  href,
  linkLabel = "See all",
}: {
  title: string
  href?: string
  linkLabel?: string
}) {
  return (
    <div className="flex items-center justify-between gap-4">
      <h2 className="text-xl font-semibold sm:text-2xl">{title}</h2>
      {href && (
        <Link
          href={href}
          className="inline-flex shrink-0 items-center gap-0.5 text-sm font-semibold text-primary"
        >
          {linkLabel}
          <ChevronRight className="size-4" />
        </Link>
      )}
    </div>
  )
}

export { SectionHeader }
