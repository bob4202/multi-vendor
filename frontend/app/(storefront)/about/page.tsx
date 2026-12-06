import type { Metadata } from "next"
import { Mail, Phone, Store } from "lucide-react"

import { EmptyState } from "@/components/common/empty-state"
import { Container } from "@/components/layout/container"
import { StoreFacts } from "@/components/shop/store-facts"
import { Card, CardContent } from "@/components/ui/card"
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
        <h1 className="text-3xl font-semibold tracking-tight text-balance">
          {branch.name}
        </h1>
        <p className="max-w-prose text-pretty text-muted-foreground">
          Order online, then collect in store or get it delivered. Everything is
          picked by hand when you order.
        </p>
      </div>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <Card className="min-w-0">
          <CardContent className="flex flex-col gap-4">
            <h2 className="font-semibold">Ordering today</h2>
            <StoreFacts branch={branch} />
            {areas.length > 0 && (
              <p className="text-sm text-muted-foreground">
                We deliver to {areas.join(", ")}.
              </p>
            )}
          </CardContent>
        </Card>

        <Card className="min-w-0">
          <CardContent className="flex flex-col gap-4">
            <h2 className="font-semibold">Find us</h2>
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
                  <Phone className="size-4 text-primary" />
                  {phone}
                </a>
              </li>
              {email && (
                <li>
                  <a
                    href={`mailto:${email}`}
                    className="inline-flex items-center gap-2 underline-offset-4 hover:underline"
                  >
                    <Mail className="size-4 text-primary" />
                    {email}
                  </a>
                </li>
              )}
            </ul>
          </CardContent>
        </Card>

        <Card className="min-w-0">
          <CardContent className="flex flex-col gap-4">
            <h2 className="font-semibold">Opening hours</h2>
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
          </CardContent>
        </Card>

        {closures.length > 0 && (
          <Card className="min-w-0">
            <CardContent className="flex flex-col gap-4">
              <h2 className="font-semibold">Special hours</h2>
              <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1.5 text-sm">
                {closures.map((c) => (
                  <div key={c.date} className="contents">
                    <dt className="text-muted-foreground">
                      {formatDateLabel(c.date)}
                    </dt>
                    <dd className="tabular-nums">
                      {c.closed ? "Closed" : `${c.open} – ${c.close}`}
                      {c.note && (
                        <span className="text-muted-foreground">
                          {" "}
                          · {c.note}
                        </span>
                      )}
                    </dd>
                  </div>
                ))}
              </dl>
            </CardContent>
          </Card>
        )}
      </div>
    </Container>
  )
}
