"use client"

import Link from "next/link"

import { AddToCartButton } from "@/components/cart/add-to-cart-button"
import { Price } from "@/components/common/price"
import { ProductImage } from "@/components/product/product-image"
import { AspectRatio } from "@/components/ui/aspect-ratio"
import { Badge } from "@/components/ui/badge"
import { Card } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"
import type { Product } from "@/types/product"

export type { Product }

// ---------------------------------------------------------------------------
// ProductCard
// ---------------------------------------------------------------------------

interface ProductCardProps {
  product: Product
  // Off inside the Featured rail, where every card is featured.
  showFeaturedBadge?: boolean
  className?: string
}

function ProductCard({
  product,
  showFeaturedBadge = true,
  className,
}: ProductCardProps) {
  const {
    id,
    name,
    category_name,
    price,
    image_urls,
    is_upsell,
    can_be_sold,
    deleted,
  } = product

  const unavailable = can_be_sold === false
  const purchasable = !deleted && !unavailable

  return (
    <Card
      className={cn(
        "relative min-w-0 gap-0 overflow-hidden py-0 transition-shadow hover:shadow-md",
        deleted && "opacity-50",
        className
      )}
    >
      {/* Full-card "stretched link" so clicking anywhere opens the product -
          sits above plain content (image, text) but below the controls
          below, which get their own stacking context to stay clickable. */}
      <Link
        href={`/products/${id}`}
        className="absolute inset-0 z-10 rounded-xl"
        aria-label={`View ${name ?? "product"} details`}
      />

      <AspectRatio ratio={1} className="relative bg-muted">
        {/* One photo per card; the product page has the full gallery. */}
        <ProductImage
          src={image_urls?.[0]}
          alt={name}
          className="transition-transform duration-300 group-hover/card:scale-[1.03]"
        />
        {(deleted || unavailable || (is_upsell && showFeaturedBadge)) && (
          <div className="absolute top-2 left-2 flex flex-wrap gap-1">
            {deleted && <Badge variant="destructive">Deleted</Badge>}
            {!deleted && unavailable && (
              <Badge variant="secondary">Unavailable</Badge>
            )}
            {is_upsell && showFeaturedBadge && (
              <Badge variant="outline" className="bg-background">
                Featured
              </Badge>
            )}
          </div>
        )}
      </AspectRatio>

      <div className="flex flex-col gap-1 px-3 pt-3">
        {category_name && (
          <span className="line-clamp-1 text-xs font-medium text-muted-foreground">
            {category_name}
          </span>
        )}
        {/* Two lines reserved, so prices line up across a row. */}
        <h3
          className={cn(
            "line-clamp-2 min-h-[2lh] text-[0.95rem] leading-snug font-medium",
            !name && "font-normal text-muted-foreground italic"
          )}
        >
          {name ?? "Unnamed product"}
        </h3>
      </div>

      <div className="mt-auto flex items-center justify-between gap-2 px-3 pt-2 pb-3">
        <Price pence={price} className="text-lg font-bold" />
        {purchasable ? (
          <AddToCartButton
            product={product}
            size="sm"
            variant="outline"
            compact
            className="relative z-20 shrink-0"
          />
        ) : (
          <span className="text-xs text-muted-foreground">
            {deleted ? "Removed" : "Unavailable"}
          </span>
        )}
      </div>
    </Card>
  )
}

// ---------------------------------------------------------------------------
// ProductCardSkeleton — mirrors ProductCard's exact box model so nothing
// shifts when real data swaps in.
// ---------------------------------------------------------------------------

function ProductCardSkeleton({ className }: { className?: string }) {
  return (
    <Card className={cn("gap-0 overflow-hidden py-0", className)}>
      <AspectRatio ratio={1}>
        <Skeleton className="h-full w-full rounded-none" />
      </AspectRatio>

      <div className="flex flex-col gap-2 px-3 pt-3">
        <Skeleton className="h-3 w-1/3" />
        <Skeleton className="h-4 w-3/4" />
        <Skeleton className="h-4 w-1/2" />
      </div>

      <div className="mt-auto flex items-center justify-between px-3 pt-2 pb-3">
        <Skeleton className="h-5 w-14" />
        <Skeleton className="h-7 w-16" />
      </div>
    </Card>
  )
}

// ---------------------------------------------------------------------------
// ProductCardGrid — convenience wrapper for the common loading/loaded switch.
// Optional; delete if you'd rather compose the grid yourself.
// ---------------------------------------------------------------------------

interface ProductCardGridProps {
  products?: Product[]
  isLoading?: boolean
  skeletonCount?: number
  showFeaturedBadge?: boolean
  className?: string
}

function ProductCardGrid({
  products,
  isLoading,
  skeletonCount = 8,
  showFeaturedBadge,
  className,
}: ProductCardGridProps) {
  return (
    <div
      className={cn(
        // Fluid columns from the space the grid actually has (a page, or the
        // shop next to its sidebar): 2 on a phone, up to 5 on a wide screen.
        "grid grid-cols-[repeat(auto-fill,minmax(min(100%,10rem),1fr))] gap-3 sm:grid-cols-[repeat(auto-fill,minmax(13rem,1fr))] sm:gap-4",
        className
      )}
    >
      {isLoading
        ? Array.from({ length: skeletonCount }).map((_, i) => (
            <ProductCardSkeleton key={i} />
          ))
        : products?.map((product) => (
            <ProductCard
              key={product.id}
              product={product}
              showFeaturedBadge={showFeaturedBadge}
            />
          ))}
    </div>
  )
}

export { ProductCard, ProductCardSkeleton, ProductCardGrid }
