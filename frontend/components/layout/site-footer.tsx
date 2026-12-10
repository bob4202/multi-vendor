import Link from "next/link"

import { Container } from "@/components/layout/container"

const LINKS = [
  { href: "/shop", label: "Shop" },
  { href: "/about", label: "Opening hours & contact" },
  { href: "/account", label: "Your orders" },
  { href: "/terms", label: "Terms of sale" },
]

function SiteFooter() {
  const year = new Date().getFullYear()

  return (
    <footer className="mt-12 border-t bg-background">
      <Container className="flex flex-col gap-4 py-8 sm:flex-row sm:items-center sm:justify-between">
        <span className="font-semibold text-primary">Grocery Shop</span>
        <nav className="flex flex-wrap gap-x-5 gap-y-2">
          {LINKS.map((link) => (
            <Link
              key={link.href}
              href={link.href}
              className="text-sm text-muted-foreground hover:text-foreground"
            >
              {link.label}
            </Link>
          ))}
        </nav>
        <p className="text-xs text-muted-foreground">&copy; {year}</p>
      </Container>
    </footer>
  )
}

export { SiteFooter }
