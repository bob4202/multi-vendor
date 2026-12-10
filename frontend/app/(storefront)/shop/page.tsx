import { Suspense } from "react"
import type { Metadata } from "next"
import Link from "next/link"

import { Container } from "@/components/layout/container"
import { ProductCardGrid } from "@/components/product/product-card"
import { CategoryNav } from "@/components/shop/category-nav"
import { SHOP_PAGE_SIZE, ShopResults } from "@/components/shop/shop-results"
import { ShopSearch } from "@/components/shop/shop-search"
import { ShopSort } from "@/components/shop/shop-sort"
import { Skeleton } from "@/components/ui/skeleton"
import { externalAPI } from "@/lib/external-api-service"
import { parseSort, shopHref } from "@/lib/shop-url"

export const metadata: Metadata = { title: "Shop" }

export default async function ShopPage({
  searchParams,
}: {
  searchParams: Promise<{
    category?: string
    q?: string
    sort?: string
    page?: string
  }>
}) {
  const { category, q, sort: sortParam, page: pageParam } = await searchParams
  const sort = parseSort(sortParam)
  const page = Math.max(1, Number(pageParam) || 1)
  const categories = await externalAPI.getCategories()
  const activeCategory = categories.find((c) => c.id === category)

  return (
    <Container className="flex flex-col gap-5 py-5 md:py-8">
      {/* Where you are, and search within it. */}
      <section className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex min-w-0 flex-col gap-1">
          {activeCategory && (
            <nav
              aria-label="Breadcrumb"
              className="text-sm text-muted-foreground"
            >
              <Link
                href={shopHref({ q, sort })}
                className="hover:text-foreground"
              >
                Shop
              </Link>{" "}
              › {activeCategory.name}
            </nav>
          )}
          <h1 className="text-3xl leading-tight font-semibold">
            {activeCategory?.name ?? "Shop"}
          </h1>
        </div>
        <ShopSearch
          q={q}
          category={category}
          sort={sort}
          className="w-full sm:w-72"
        />
      </section>

      <div className="flex items-center gap-3">
        <CategoryNav
          categories={categories}
          active={category}
          q={q}
          sort={sort}
          className="flex-1"
        />
        <ShopSort
          sort={sort}
          category={category}
          q={q}
          className="w-auto shrink-0 sm:w-48"
        />
      </div>

      <Suspense
        key={`${category ?? ""}|${q ?? ""}|${sort}|${page}`}
        fallback={<ShopResultsSkeleton />}
      >
        <ShopResults category={category} q={q} sort={sort} page={page} />
      </Suspense>
    </Container>
  )
}

function ShopResultsSkeleton() {
  return (
    <div className="flex flex-col gap-4">
      <Skeleton className="h-5 w-24" />
      <ProductCardGrid isLoading skeletonCount={SHOP_PAGE_SIZE / 2} />
    </div>
  )
}
