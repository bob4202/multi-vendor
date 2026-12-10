"use client"

import { usePathname } from "next/navigation"
import { Search } from "lucide-react"

import { cn } from "@/lib/utils"

// Search pill in the header. A plain GET form to /shop, so it works from any
// page; hidden on /shop itself, whose own search box keeps the category and
// sort.
function HeaderSearch({ className }: { className?: string }) {
  if (usePathname() === "/shop") return null
  return (
    <form action="/shop" role="search" className={cn("relative", className)}>
      <Search className="pointer-events-none absolute top-1/2 left-4 size-4 -translate-y-1/2 text-muted-foreground" />
      <input
        type="search"
        name="q"
        placeholder="Search products"
        aria-label="Search products"
        className="h-11 w-full rounded-xl border bg-background pr-4 pl-11 text-sm shadow-sm outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-search-cancel-button]:hidden"
      />
    </form>
  )
}

export { HeaderSearch }
