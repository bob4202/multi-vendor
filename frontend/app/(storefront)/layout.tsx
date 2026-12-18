import type { ReactNode } from "react"

import { CartDrawer } from "@/components/cart/cart-drawer"
import { SiteHeader } from "@/components/layout/site-header"
import { BottomNav } from "@/components/layout/bottom-nav"
import { SiteFooter } from "@/components/layout/site-footer"
import { ShopNotFound } from "@/components/shop/shop-not-found"
import { StoreStrip } from "@/components/shop/store-strip"
import { externalAPI } from "@/lib/external-api-service"

// Chrome shared by every storefront page (header/nav/footer). Root layout
// stays minimal (fonts, theme) so a future route group - an admin section,
// say - can opt out of this shell entirely rather than fight it.
export default async function StorefrontLayout({
  children,
}: {
  children: ReactNode
}) {
  // For the store strip and the drawer's delivery hints: an API hiccup
  // mustn't take down every page, so a failure just hides them.
  const branch = await externalAPI.getBranch().catch(() => undefined)
  // null: no shop at this address (or it isn't set up yet). The page itself
  // never renders, so it can't show anything from another store.
  if (branch === null) return <ShopNotFound />

  return (
    <div className="flex min-h-svh flex-col">
      <SiteHeader />
      {branch && <StoreStrip branch={branch} />}
      <main className="flex-1">{children}</main>
      <SiteFooter />
      <BottomNav />
      <CartDrawer delivery={branch?.fulfilment.delivery} />
    </div>
  )
}
