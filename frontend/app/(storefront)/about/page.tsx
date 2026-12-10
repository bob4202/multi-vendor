import type { Metadata } from "next"
import { Mail, Phone, Store } from "lucide-react"

import { EmptyState } from "@/components/common/empty-state"
import { Container } from "@/components/layout/container"
import { StoreFacts } from "@/components/shop/store-facts"
import { externalAPI } from "@/lib/external-api-service"
import { formatDateLabel } from "@/lib/format"

export const metadata: Metadata = { title: "About" }

const DAYS = [
  "Monday",
  "Tuesday",
  "Wednesday",
  "Thursday",
  "Friday",
  "Saturday",
  "Sunday",
]

export default async function AboutPage() {
  const branch = await externalAPI.getBranch()
  if (!branch) {
    return (
      <Container className="py-8">
        <EmptyState
          icon={Store}
          title="Shop details coming soon"
          description="This shop hasn't added its details yet."
        />
      </Container>
    )
  }

  const { address, phone, email } = branch
  const addressLines = [
    address.line1,
    address.line2,
    address.city,
    address.postcode,
  ].filter(Boolean)
  const today = new Intl.DateTimeFormat("en-CA", {
    timeZone: branch.timezone,
  }).format(new Date())
  const closures = branch.closures.filter((c) => c.date >= today)
  const areas = branch.fulfilment.delivery.enabled
    ? branch.fulfilment.delivery.postcode_prefixes
    : []

  return (
    <Container className="flex flex-col gap-8 py-8">
      <div className="flex flex-col gap-2">
        <h1 className="text-2xl font-semibold text-balance sm:text-3xl">
          {branch.name}
        </h1>
      </div>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <section className="flex min-w-0 flex-col gap-3 rounded-xl bg-card p-4 sm:p-5">
          <h2 className="text-lg font-bold">Ordering today</h2>
          <StoreFacts branch={branch} />
          {areas.length > 0 && (
            <p className="text-sm text-muted-foreground">
              We deliver to {areas.join(", ")}.
            </p>
          )}
        </section>

        <section className="flex min-w-0 flex-col gap-3 rounded-xl bg-card p-4 sm:p-5">
          <h2 className="text-lg font-bold">Find us</h2>
          {addressLines.length > 0 && (
            <address className="text-sm not-italic">
              {addressLines.map((line) => (
                <span key={line} className="block">
                  {line}
                </span>
              ))}
            </address>
          )}
          <ul className="flex flex-col gap-2 text-sm">
            <li>
              <a
                href={`tel:${phone.replace(/\s+/g, "")}`}
                className="inline-flex items-center gap-2 underline-offset-4 hover:underline"
              >
                <Phone className="size-4 text-muted-foreground" />
                {phone}
              </a>
            </li>
            {email && (
              <li>
                <a
                  href={`mailto:${email}`}
                  className="inline-flex items-center gap-2 underline-offset-4 hover:underline"
                >
                  <Mail className="size-4 text-muted-foreground" />
                  {email}
                </a>
              </li>
            )}
          </ul>
        </section>

        <section className="flex min-w-0 flex-col gap-3 rounded-xl bg-card p-4 sm:p-5">
          <h2 className="text-lg font-bold">Opening hours</h2>
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 text-sm">
            {DAYS.map((name, i) => {
              const hours = branch.opening_hours.find((h) => h.day === i + 1)
              return (
                <div key={name} className="contents">
                  <dt className="text-muted-foreground">{name}</dt>
                  <dd className="tabular-nums">
                    {hours ? `${hours.open} – ${hours.close}` : "Closed"}
                  </dd>
                </div>
              )
            })}
          </dl>
        </section>

        {closures.length > 0 && (
          <section className="flex min-w-0 flex-col gap-3 rounded-xl bg-card p-4 sm:p-5">
            <h2 className="text-lg font-bold">Special hours</h2>
            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 text-sm">
              {closures.map((c) => (
                <div key={c.date} className="contents">
                  <dt className="text-muted-foreground">
                    {formatDateLabel(c.date)}
                  </dt>
                  <dd className="tabular-nums">
                    {c.closed ? "Closed" : `${c.open} – ${c.close}`}
                    {c.note && (
                      <span className="text-muted-foreground"> · {c.note}</span>
                    )}
                  </dd>
                </div>
              ))}
            </dl>
          </section>
        )}
      </div>
    </Container>
  )
}
