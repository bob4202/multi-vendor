import Link from "next/link"

import { shopHref } from "@/lib/shop-url"
import { cn } from "@/lib/utils"
import type { Category } from "@/types/category"
import type { ProductSort } from "@/types/product"

interface CategoryNavProps {
  categories: Category[]
  active?: string
  // Kept when switching category, so a search narrows across categories.
  q?: string
  sort?: ProductSort
  className?: string
}

// One row of category chips, scrolling sideways when they don't fit.
function CategoryNav({
  categories,
  active,
  q,
  sort,
  className,
}: CategoryNavProps) {
  const options = [{ id: undefined, name: "All products" }, ...categories]

  return (
    <nav aria-label="Categories" className={cn("min-w-0", className)}>
      <ul className="flex [scrollbar-width:none] gap-2 overflow-x-auto">
        {options.map((cat) => {
          const isActive = cat.id === active
          return (
            <li key={cat.id ?? "all"} className="shrink-0">
              <Link
                href={shopHref({ category: cat.id, q, sort })}
                aria-current={isActive ? "page" : undefined}
                className={cn(
                  "flex h-9 items-center rounded-lg px-3 text-[0.95rem] whitespace-nowrap transition-colors",
                  isActive
                    ? "bg-primary font-medium text-primary-foreground"
                    : "text-muted-foreground hover:text-foreground"
                )}
              >
                {cat.name}
              </Link>
            </li>
          )
        })}
      </ul>
    </nav>
  )
}

export { CategoryNav }
