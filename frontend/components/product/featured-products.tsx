import { SectionHeader } from "@/components/common/section-header"
import { ProductCardGrid } from "@/components/product/product-card"
import type { Product } from "@/types/product"

// One row on a wide screen.
export const FEATURED_COUNT = 5

interface FeaturedProductsProps {
  products: Product[]
}

// Products the branch marked as featured. Hidden entirely when there are
// none, rather than showing an empty section.
function FeaturedProducts({ products }: FeaturedProductsProps) {
  if (products.length === 0) return null

  return (
    <section className="flex flex-col gap-3">
      <SectionHeader title="This week's picks" href="/shop" />
      {/* Phones: a swipeable row running to the screen edge, with the next
          card peeking in so it's clearly scrollable (same pattern as
          CartSuggestions). From sm: the same grid and card size as
          Products below. */}
      <ProductCardGrid
        products={products}
        showFeaturedBadge={false}
        className="-mx-4 snap-x snap-mandatory scroll-px-4 [scrollbar-width:none] auto-cols-[44%] grid-flow-col grid-cols-none overflow-x-auto px-4 *:snap-start sm:mx-0 sm:snap-none sm:auto-cols-auto sm:grid-flow-row sm:overflow-visible sm:px-0"
      />
    </section>
  )
}

export { FeaturedProducts }
