import { SectionHeader } from "@/components/common/section-header"
import { CategoryMosaic } from "@/components/home/category-mosaic"
import { Container } from "@/components/layout/container"
import {
  FEATURED_COUNT,
  FeaturedProducts,
} from "@/components/product/featured-products"
import { ProductCardGrid } from "@/components/product/product-card"
import { externalAPI } from "@/lib/external-api-service"

const MORE_COUNT = 10
// Five categories plus "View all" fill one row on a wide screen.
const MOSAIC_COUNT = 5

export default async function Page() {
  const [branch, categories, featured, more] = await Promise.all([
    externalAPI.getBranch(),
    externalAPI.getCategories(),
    externalAPI.getProducts({ featured: true, pageSize: FEATURED_COUNT }),
    externalAPI.getProducts({ pageSize: MORE_COUNT + FEATURED_COUNT }),
  ])
  // One product per category gives each tile its photo and item count.
  const tiles = (
    await Promise.all(
      categories.slice(0, MOSAIC_COUNT).map(async (c) => {
        const res = await externalAPI.getProducts({
          category: c.id,
          pageSize: 1,
        })
        return {
          id: c.id,
          name: c.name,
          count: res.totalCount,
          image: res.products[0]?.image_urls?.[0],
        }
      })
    )
  ).filter((t) => t.count > 0)

  const featuredIds = new Set(featured.products.map((p) => p.id))
  const others = more.products
    .filter((p) => !featuredIds.has(p.id))
    .slice(0, MORE_COUNT)

  return (
    <Container className="flex flex-col gap-10 py-5 md:py-6">
      {/* The store's facts sit in the strip under the header; the page
          opens straight on the category bento. */}
      <h1 className="sr-only">{branch?.name ?? "Grocery Shop"}</h1>

      {tiles.length > 0 && (
        <section className="flex flex-col gap-3">
          <SectionHeader title="Shop by category" href="/shop" />
          <CategoryMosaic tiles={tiles} />
        </section>
      )}

      <FeaturedProducts products={featured.products} />

      {others.length > 0 && (
        <section className="flex flex-col gap-3">
          <SectionHeader title="More to shop" href="/shop" />
          <ProductCardGrid products={others} />
        </section>
      )}
    </Container>
  )
}
