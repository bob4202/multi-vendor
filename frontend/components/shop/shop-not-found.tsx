import { Store } from "lucide-react"

import { EmptyState } from "@/components/common/empty-state"
import { Container } from "@/components/layout/container"

// Shown instead of the storefront when no shop uses this web address.
export function ShopNotFound() {
  return (
    <main className="flex min-h-svh items-center">
      <Container className="py-16">
        <EmptyState
          icon={Store}
          title="We couldn't find this shop"
          description="Check the web address and try again."
        />
      </Container>
    </main>
  )
}
