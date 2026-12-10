import { Container } from "@/components/layout/container"
import { ProductCardGrid } from "@/components/product/product-card"
import { Skeleton } from "@/components/ui/skeleton"

// First visit only - after that, filter changes are handled by the keyed
// Suspense around the results in page.tsx.
export default function ShopLoading() {
  return (
    <Container className="flex flex-col gap-5 py-5 md:py-8">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <Skeleton className="h-10 w-40" />
        <Skeleton className="h-10 w-full rounded-full sm:w-72" />
      </div>
      <div className="flex gap-2 overflow-hidden">
        {Array.from({ length: 6 }).map((_, i) => (
          <Skeleton key={i} className="h-9 w-24 shrink-0 rounded-full" />
        ))}
      </div>
      <ProductCardGrid isLoading skeletonCount={10} />
    </Container>
  )
}
