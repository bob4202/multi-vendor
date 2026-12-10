import Link from "next/link"

import { Container } from "@/components/layout/container"
import { HeaderSearch } from "@/components/layout/header-search"
import { NavAccount } from "@/components/layout/nav-account"
import { ThemeToggle } from "@/components/layout/theme-toggle"
import { NAV_LINKS } from "@/lib/nav-links"
import { NavCart } from "../cart/nav-cart"

// Desktop: logo, links, search pill, icons in one row. Phones: logo and
// basket on top, search pill below; the rest lives in BottomNav.
function SiteHeader() {
  return (
    <header className="sticky top-0 z-40 bg-background">
      <Container className="flex h-16 items-center gap-6">
        <Link href="/" className="shrink-0 text-lg font-semibold text-primary">
          Grocery Shop
        </Link>

        <nav className="hidden items-center gap-1 md:flex">
          {NAV_LINKS.filter((link) => link.href !== "/").map((link) => (
            <Link
              key={link.href}
              href={link.href}
              className="rounded-full px-3 py-2 text-sm font-semibold text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            >
              {link.label}
            </Link>
          ))}
        </nav>

        <HeaderSearch className="hidden max-w-md flex-1 md:block" />

        <div className="ml-auto flex items-center gap-1">
          <div className="hidden md:contents">
            <ThemeToggle />
            <NavAccount />
          </div>
          <NavCart />
        </div>
      </Container>
      <Container className="pb-3 md:hidden">
        <HeaderSearch />
      </Container>
    </header>
  )
}

export { SiteHeader }
