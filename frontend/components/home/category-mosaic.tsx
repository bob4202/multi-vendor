import Link from "next/link"
import { ChevronRight } from "lucide-react"

import { ProductImage } from "@/components/product/product-image"
import { shopHref } from "@/lib/shop-url"

export interface CategoryTile {
  id: string
  name: string
  count: number
  image?: string
}

// Categories as square photos with a plain label under each, and a last
// "View all" tile made of four of their photos. Three across on phones,
// six on a wide screen.
function CategoryMosaic({ tiles }: { tiles: CategoryTile[] }) {
  if (tiles.length === 0) return null
  return (
    <ul className="grid grid-cols-3 gap-x-2.5 gap-y-4 sm:grid-cols-4 lg:grid-cols-6">
      {tiles.map((tile) => (
        <li key={tile.id} className="min-w-0">
          <Link
            href={shopHref({ category: tile.id })}
            className="group/tile flex flex-col gap-2"
          >
            <span className="relative aspect-square overflow-hidden rounded-xl bg-card">
              <ProductImage
                src={tile.image}
                alt=""
                className="absolute inset-0 transition-transform duration-300 group-hover/tile:scale-[1.03]"
              />
            </span>
            <TileLabel>{tile.name}</TileLabel>
          </Link>
        </li>
      ))}
      <li className="min-w-0">
        <Link href="/shop" className="group/tile flex flex-col gap-2">
          <span className="grid aspect-square grid-cols-2 gap-1 overflow-hidden rounded-xl">
            {Array.from({ length: 4 }).map((_, i) => (
              <span
                key={i}
                className="relative overflow-hidden rounded-md bg-card"
              >
                <ProductImage
                  src={tiles[i]?.image}
                  alt=""
                  className="absolute inset-0"
                  iconClassName="size-4"
                />
              </span>
            ))}
          </span>
          <TileLabel>View all</TileLabel>
        </Link>
      </li>
    </ul>
  )
}

function TileLabel({ children }: { children: React.ReactNode }) {
  return (
    <span className="line-clamp-2 text-sm leading-snug sm:text-[0.95rem]">
      {children}
      <ChevronRight className="ml-0.5 inline size-4 align-[-0.15em]" />
    </span>
  )
}

export { CategoryMosaic }
