import type { Metadata } from "next"
import Link from "next/link"
import { ChevronRight, Plus, Search, Store } from "lucide-react"

import { EmptyState } from "@/components/common/empty-state"
import { LinkTabs } from "@/components/common/link-tabs"
import { PageHeader } from "@/components/common/page-header"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminAPI } from "@/lib/admin/api"
import { cn } from "@/lib/utils"

export const metadata: Metadata = { title: "Vendors" }

type Props = { searchParams: Promise<{ q?: string; show?: string }> }

const SHOW = [
  { value: "active", label: "Active" },
  { value: "deactivated", label: "Deactivated" },
  { value: "all", label: "All" },
] as const

// Green = trading, amber = still being set up, grey = switched off.
function vendorState(v: {
  is_active: boolean
  branch_count: number
  user_count: number
}) {
  if (!v.is_active)
    return { label: "Deactivated", dot: "bg-muted-foreground/40" }
  if (v.branch_count === 0 || v.user_count === 0)
    return { label: "Setting up", dot: "bg-warning" }
  return { label: "Active", dot: "bg-success" }
}

function plural(n: number, word: string) {
  return `${n} ${word}${n === 1 ? "" : "s"}`
}

export default async function VendorsPage({ searchParams }: Props) {
  const { q, show: showParam } = await searchParams
  const show = SHOW.find((s) => s.value === showParam)?.value ?? "active"
  const all = await adminAPI.listVendors(q)
  // shortcut: filtered here because the list isn't paginated; move to an
  // API ?status= param if it ever is.
  const vendors = all.filter((v) =>
    show === "all" ? true : show === "active" ? v.is_active : !v.is_active
  )
  const hrefFor = (value: string) => {
    const params = new URLSearchParams({ show: value })
    if (q) params.set("q", q)
    return `/admin/vendors?${params}`
  }

  return (
    <>
      <PageHeader
        title="Vendors"
        description="Businesses trading on the platform, and their branches."
        actions={
          <Button
            nativeButton={false}
            render={<Link href="/admin/vendors/new" />}
          >
            <Plus />
            Onboard a vendor
          </Button>
        }
      />

      <form action="/admin/vendors" className="mb-4 flex gap-2">
        <input type="hidden" name="show" value={show} />
        <div className="relative flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            name="q"
            type="search"
            defaultValue={q}
            placeholder="Search by name or slug"
            className="pl-8"
          />
        </div>
        <Button type="submit" variant="outline">
          Search
        </Button>
      </form>

      <LinkTabs
        className="mb-4"
        tabs={SHOW.map((s) => ({
          href: hrefFor(s.value),
          label: s.label,
          active: s.value === show,
        }))}
      />

      {vendors.length === 0 ? (
        <EmptyState
          icon={Store}
          title={
            q
              ? "No vendors match"
              : all.length > 0
                ? "None here"
                : "No vendors yet"
          }
          description={
            q
              ? `Nothing matches "${q}".`
              : all.length > 0
                ? "Try another tab."
                : "Onboard your first vendor to get started."
          }
          className="rounded-xl border"
        />
      ) : (
        <ul className="flex flex-col divide-y rounded-xl border">
          {vendors.map((v) => {
            const state = vendorState(v)
            return (
              <li key={v.id}>
                <Link
                  href={`/admin/vendors/${v.id}`}
                  className={cn(
                    "flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/50",
                    !v.is_active && "opacity-60 hover:opacity-100"
                  )}
                >
                  <span
                    className={cn("size-2.5 shrink-0 rounded-full", state.dot)}
                    aria-hidden
                  />
                  <div className="flex min-w-0 flex-1 flex-col">
                    <span className="flex items-center gap-2 font-medium">
                      <span className="truncate">{v.name}</span>
                      <span className="text-xs font-normal text-muted-foreground">
                        {state.label}
                      </span>
                    </span>
                    <span className="truncate text-xs text-muted-foreground">
                      <span className="font-mono">{v.slug}</span> ·{" "}
                      {plural(v.branch_count, "branch")} ·{" "}
                      {plural(v.user_count, "user")}
                    </span>
                  </div>
                  {v.pending_invites > 0 && (
                    <Badge className="bg-warning/15 text-warning">
                      {plural(v.pending_invites, "pending invite")}
                    </Badge>
                  )}
                  <ChevronRight className="size-4 shrink-0 text-muted-foreground" />
                </Link>
              </li>
            )
          })}
        </ul>
      )}
    </>
  )
}
