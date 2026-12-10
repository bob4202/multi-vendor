"use client"

import Link from "next/link"
import { usePathname } from "next/navigation"
import { Home, LayoutGrid, ShoppingBag, UserRound } from "lucide-react"

import { useCart } from "@/components/cart/cart-provider"
import { cn } from "@/lib/utils"

const TABS = [
  { href: "/", label: "Home", icon: Home, exact: true },
  { href: "/shop", label: "Shop", icon: LayoutGrid },
  { href: "/cart", label: "Basket", icon: ShoppingBag },
  { href: "/account", label: "Account", icon: UserRound },
]

// Pages with their own fixed bottom bar (add to basket, checkout) hide the
// tabs, like an app's flow screens.
const HIDDEN_ON = ["/products/", "/cart", "/checkout"]

// App-style tab bar for phones. Renders a spacer too, so the footer isn't
// hidden behind the bar.
function BottomNav() {
  const pathname = usePathname()
  const { totalItems } = useCart()
  if (HIDDEN_ON.some((p) => pathname.startsWith(p))) return null

  return (
    <>
      <div className="h-16 md:hidden" aria-hidden />
      <nav
        aria-label="Main"
        className="fixed inset-x-0 bottom-0 z-30 grid grid-cols-4 border-t bg-background pb-[env(safe-area-inset-bottom)] md:hidden"
      >
        {TABS.map(({ href, label, icon: Icon, exact }) => {
          const active = exact ? pathname === href : pathname.startsWith(href)
          return (
            <Link
              key={href}
              href={href}
              aria-current={active ? "page" : undefined}
              className={cn(
                "relative flex h-16 flex-col items-center justify-center gap-1 text-[0.7rem] font-semibold",
                active ? "text-primary" : "text-muted-foreground"
              )}
            >
              <Icon className="size-5" />
              {label}
              {href === "/cart" && totalItems > 0 && (
                <span className="absolute top-2 left-1/2 ml-1.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-primary px-1 text-[0.65rem] text-primary-foreground tabular-nums">
                  {totalItems > 99 ? "99+" : totalItems}
                </span>
              )}
            </Link>
          )
        })}
      </nav>
    </>
  )
}

export { BottomNav }
