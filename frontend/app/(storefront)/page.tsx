import Link from "next/link"
import { ArrowRight } from "lucide-react"

import { Container } from "@/components/layout/container"
import {
  FEATURED_COUNT,
  FeaturedProducts,
} from "@/components/product/featured-products"
import { ProductCardGrid } from "@/components/product/product-card"
import { Button } from "@/components/ui/button"
import { externalAPI } from "@/lib/external-api-service"
import { shopHref } from "@/lib/shop-url"

const MORE_COUNT = 10

export default async function Page() {
  const [branch, categories, featured, more] = await Promise.all([
    externalAPI.getBranch(),
    externalAPI.getCategories(),
    externalAPI.getProducts({ featured: true, pageSize: FEATURED_COUNT }),
    externalAPI.getProducts({ pageSize: MORE_COUNT + FEATURED_COUNT }),
  ])
  const featuredIds = new Set(featured.products.map((p) => p.id))
  const others = more.products
    .filter((p) => !featuredIds.has(p.id))
    .slice(0, MORE_COUNT)

  return (
    <>
      <section className="bg-muted/40">
        <Container className="py-10 md:py-14">
          <div className="flex min-w-0 flex-col gap-4">
            <h1 className="text-[clamp(2rem,1.4rem+2.5vw,3rem)] leading-tight font-semibold tracking-tight text-balance">
              {branch?.name ?? "Grocery Shop"}
            </h1>
            <p className="max-w-prose text-lg text-pretty text-muted-foreground">
              Fresh from your local shop and picked by hand. Order online, then
              collect in store or get it delivered.
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                size="lg"
                nativeButton={false}
                render={<Link href="/shop" />}
              >
                Shop now
                <ArrowRight />
              </Button>
              <Button
                size="lg"
                variant="ghost"
                nativeButton={false}
                render={<Link href="/about" />}
              >
                Opening hours
              </Button>
            </div>
          </div>
        </Container>
      </section>

      <Container className="flex flex-col gap-10 py-8">
        {categories.length > 0 && (
          <nav aria-label="Categories" className="flex flex-col gap-4">
            <h2 className="text-xl font-semibold">Shop by category</h2>
            <ul className="-mx-4 flex [scrollbar-width:none] gap-2 overflow-x-auto px-4 sm:mx-0 sm:flex-wrap sm:px-0">
              {categories.map((cat) => (
                <li key={cat.id} className="shrink-0">
                  <Link
                    href={shopHref({ category: cat.id })}
                    className="block rounded-full border bg-card px-4 py-2 text-sm font-medium whitespace-nowrap transition-colors hover:border-primary hover:text-primary"
                  >
                    {cat.name}
                  </Link>
                </li>
              ))}
            </ul>
          </nav>
        )}

        <FeaturedProducts products={featured.products} />

        {others.length > 0 && (
          <section className="flex flex-col gap-4">
            <div className="flex items-baseline justify-between gap-4">
              <h2 className="text-xl font-semibold">More to shop</h2>
              <Link
                href="/shop"
                className="inline-flex items-center gap-1 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground"
              >
                See all products
                <ArrowRight className="size-4" />
              </Link>
            </div>
            <ProductCardGrid products={others} />
          </section>
        )}
      </Container>
    </>
  )
}
