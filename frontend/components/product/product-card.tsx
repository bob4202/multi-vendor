"use client"

import Link from "next/link"

import { AddToCartButton } from "@/components/cart/add-to-cart-button"
import { Price } from "@/components/common/price"
import { ProductImage } from "@/components/product/product-image"
import { Badge } from "@/components/ui/badge"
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
  const { id, name, price, image_urls, is_upsell, can_be_sold, deleted } =
    product

  const unavailable = can_be_sold === false
  const purchasable = !deleted && !unavailable

  return (
    <div
      className={cn(
        "group/card relative flex min-w-0 flex-col gap-2",
        deleted && "opacity-50",
        className
      )}
    >
      {/* Full-card "stretched link" so clicking anywhere opens the product -
          sits above plain content (image, text) but below the controls,
          which get their own stacking context to stay clickable. */}
      <Link
        href={`/products/${id}`}
        className="absolute inset-0 z-10 rounded-xl"
        aria-label={`View ${name ?? "product"} details`}
      />

      {/* Unframed, like a shelf: the photo sits on the page and the text
          under it. One photo; the product page has the full gallery. */}
      <div className="relative aspect-square overflow-hidden rounded-xl bg-card">
        <ProductImage
          src={image_urls?.[0]}
          alt={name}
          className="transition-transform duration-300 group-hover/card:scale-[1.03]"
        />
        {(deleted || unavailable || (is_upsell && showFeaturedBadge)) && (
          <div className="absolute top-1.5 left-1.5 flex flex-wrap gap-1">
            {deleted && <Badge variant="destructive">Deleted</Badge>}
            {!deleted && unavailable && (
              <Badge variant="secondary">Unavailable</Badge>
            )}
            {is_upsell && showFeaturedBadge && (
              <Badge className="bg-highlight text-highlight-foreground">
                Featured
              </Badge>
            )}
          </div>
        )}
      </div>

      {/* Price right under the name; rows may end a line apart. */}
      <h3
        className={cn(
          "line-clamp-2 text-sm leading-snug",
          !name && "text-muted-foreground italic"
        )}
      >
        {name ?? "Unnamed product"}
      </h3>
      <div className="-mt-1 flex min-h-9 items-center justify-between gap-2">
        <Price pence={price} className="font-semibold tabular-nums" />
        {purchasable && (
          <div className="relative z-20">
            <AddToCartButton product={product} size="sm" compact />
          </div>
        )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// ProductCardSkeleton — mirrors ProductCard's exact box model so nothing
// shifts when real data swaps in.
// ---------------------------------------------------------------------------

function ProductCardSkeleton({ className }: { className?: string }) {
  return (
    <div className={cn("flex flex-col gap-2", className)}>
      <Skeleton className="aspect-square w-full rounded-xl" />
      <div className="flex flex-col gap-1.5 text-sm leading-snug">
        <Skeleton className="h-4 w-3/4" />
        <Skeleton className="h-4 w-1/2" />
      </div>
      <div className="flex h-9 items-center justify-between">
        <Skeleton className="h-4 w-12" />
        <Skeleton className="size-9 rounded-full" />
      </div>
    </div>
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
        "grid grid-cols-[repeat(auto-fill,minmax(min(100%,10rem),1fr))] gap-x-4 gap-y-7 sm:grid-cols-[repeat(auto-fill,minmax(11rem,1fr))]",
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
