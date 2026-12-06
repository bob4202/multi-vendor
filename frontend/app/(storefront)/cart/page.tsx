import type { Metadata } from "next"

import { externalAPI } from "@/lib/external-api-service"

import { CartView } from "./cart-view"

export const metadata: Metadata = { title: "Basket" }

export default async function CartPage() {
  const branch = await externalAPI.getBranch().catch(() => null)
  return <CartView delivery={branch?.fulfilment.delivery} />
}
