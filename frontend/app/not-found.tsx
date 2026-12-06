import { SiteFooter } from "@/components/layout/site-footer"
import { SiteHeader } from "@/components/layout/site-header"
import NotFound from "@/app/(storefront)/not-found"

// URLs that match no route render here, outside the storefront layout, so
// the shop's header and footer are added back by hand.
export default function RootNotFound() {
  return (
    <div className="flex min-h-svh flex-col">
      <SiteHeader />
      <main className="flex-1">
        <NotFound />
      </main>
      <SiteFooter />
    </div>
  )
}
