import Link from "next/link"
import { ArrowRight } from "lucide-react"

import { ProductCardGrid } from "@/components/product/product-card"
import type { Product } from "@/types/product"

export const FEATURED_COUNT = 8

interface FeaturedProductsProps {
  products: Product[]
}

// Products the branch marked as featured. Hidden entirely when there are
// none, rather than showing an empty section.
function FeaturedProducts({ products }: FeaturedProductsProps) {
  if (products.length === 0) return null

  return (
    <section className="flex flex-col gap-4">
      <div className="flex items-baseline justify-between gap-4">
        <h2 className="text-xl font-semibold">Featured</h2>
        <Link
          href="/shop"
          className="inline-flex items-center gap-1 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground"
        >
          Shop all
          <ArrowRight className="size-4" />
        </Link>
      </div>
      {/* Phones: a swipeable row running to the screen edge, with the next
          card peeking in so it's clearly scrollable (same pattern as
          CartSuggestions). From sm: the same grid and card size as
          Products below. */}
      <ProductCardGrid
        products={products}
        showFeaturedBadge={false}
        className="-mx-4 auto-cols-[44%] grid-flow-col grid-cols-none snap-x snap-mandatory scroll-px-4 [scrollbar-width:none] overflow-x-auto px-4 *:snap-start sm:mx-0 sm:auto-cols-auto sm:grid-flow-row sm:snap-none sm:overflow-visible sm:px-0"
      />
    </section>
  )
}

export { FeaturedProducts }
