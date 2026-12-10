import Link from "next/link"
import { Search, SearchX } from "lucide-react"

import { EmptyState } from "@/components/common/empty-state"
import { Container } from "@/components/layout/container"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"

export default function NotFound() {
  return (
    <Container className="py-16">
      <EmptyState
        icon={SearchX}
        title="We couldn't find that page"
        description="It may have moved, or the link is out of date."
        action={
          <div className="flex flex-col items-center gap-3">
            <form action="/shop" className="flex w-full max-w-sm gap-2">
              <div className="relative flex-1">
                <Search className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  name="q"
                  type="search"
                  placeholder="Search products"
                  aria-label="Search products"
                  className="h-10 rounded-full border-transparent bg-card pl-10"
                />
              </div>
              <Button type="submit" className="h-10 rounded-full px-5">
                Search
              </Button>
            </form>
            <Link
              href="/shop"
              className="text-sm font-medium text-primary underline-offset-4 hover:underline"
            >
              Or browse the shop
            </Link>
          </div>
        }
      />
    </Container>
  )
}
