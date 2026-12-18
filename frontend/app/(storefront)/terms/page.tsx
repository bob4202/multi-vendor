import type { Metadata } from "next"

import { Container } from "@/components/layout/container"
import { TERMS_VERSION } from "@/lib/customer/constants"
import { formatDateLabel } from "@/lib/format"

export const metadata: Metadata = { title: "Terms" }

// Plain-English ordering terms. Customers tick these at checkout and the
// order records TERMS_VERSION, so bump it whenever this page changes.
// Draft wording: have it checked before launch.
const SECTIONS: { title: string; body: string[] }[] = [
  {
    title: "Placing an order",
    body: [
      "When you place an order, the shop has a few minutes to accept it. If it doesn't, the order is cancelled automatically and you aren't charged.",
      "Collection and delivery orders are for a one-hour time slot you choose at checkout, up to 5 days ahead.",
    ],
  },
  {
    title: "Out-of-stock items and substitutes",
    body: [
      "Our products are fresh, so occasionally something runs out after you order.",
      "If you allow substitutes, the shop may offer a similar product. We always ask you first, and you never pay more than the price of what you originally ordered. If the substitute costs less, you pay the lower price.",
      "If you don't answer in time, or you turn off substitutes at checkout, the item is removed and your total goes down.",
    ],
  },
  {
    title: "Collecting your order",
    body: [
      "We'll tell you when your order is ready, with a collection code. Please show the code at the counter.",
      "Please collect within one hour of being told your order is ready, or by the shop's closing time if that's sooner. The time is shown on your order page.",
      "Because the products are perishable and prepared for you, orders that aren't collected in time are cancelled and are not refunded.",
    ],
  },
  {
    title: "Who you're buying from",
    body: [
      "You buy from the shop, not from us. Grocery Shop runs this website for the shop; the shop sells you the products and takes your payment.",
      "Your card is paid to the shop's own account with its card payment provider (Stripe). Your bank statement usually shows the shop's name. We never hold your money and never see your full card details.",
    ],
  },
  {
    title: "Paying",
    body: [
      "You pay by card when you place your order. Apple Pay and Google Pay count as card payments.",
      "First, the order total is put on hold on your card. A hold isn't a payment: the money stays in your account, but you can't spend it while it's held, and your bank may show it as \"pending\". Your order goes to the shop once the hold is in place. If it isn't in place by the time shown on your order page, the order is cancelled.",
      "When your order is ready, the shop takes the final total shown on your order page, after any substitutes or removed items. Only then is money taken. The rest of the hold is released.",
      "If the shop declines or cancels your order before it's ready, or doesn't accept it in time, the whole hold is released and nothing is taken.",
      "Your bank decides how fast a released hold disappears from your account. It's often within a few days, but it can take longer.",
    ],
  },
  {
    title: "Refunds",
    body: [
      "Refunds come from the shop. If something was wrong with your order, call the shop; it can refund all or part of what you paid.",
      "A refund always goes back to the card you paid with. It usually reaches your account within 10 working days, depending on your bank.",
      "Once your order is ready, it can't be cancelled, because the products are fresh and prepared for you. The one exception: if your card can't be charged when the order is ready, the shop may try again or cancel the order, and you can't take the order until it's paid. Orders that aren't collected in time are not refunded (see \"Collecting your order\").",
      "Very rarely a refund can't reach your card, for example because the card was closed. The shop can see this on your order and will sort it out with you. Please call the shop if a refund hasn't arrived after 10 working days.",
    ],
  },
  {
    title: "Questions",
    body: [
      "If something isn't right with your order or a payment, please call the shop. You'll find the number in your order emails and on the About page.",
    ],
  },
]

export default function TermsPage() {
  return (
    <Container className="max-w-2xl py-8">
      <h1 className="text-2xl font-semibold sm:text-3xl">Ordering terms</h1>
      <p className="mt-1 text-sm text-muted-foreground">
        Version of {formatDateLabel(TERMS_VERSION)}
      </p>
      <div className="mt-6 flex flex-col gap-4">
        {SECTIONS.map((section) => (
          <section
            key={section.title}
            className="flex flex-col gap-2 rounded-xl bg-card p-4 sm:p-5"
          >
            <h2 className="text-lg font-bold">{section.title}</h2>
            {section.body.map((p) => (
              <p
                key={p}
                className="text-sm leading-relaxed text-muted-foreground"
              >
                {p}
              </p>
            ))}
          </section>
        ))}
      </div>
    </Container>
  )
}
