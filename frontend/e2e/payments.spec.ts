import { expect, test, type Page } from "@playwright/test"

// Card payments end to end, with the API's fake provider standing in for
// Stripe. Needs the stack from scripts/e2e.sh (seeded demo data).

const branchId = process.env.E2E_BRANCH_ID ?? ""
// The seeded owner (backend/cmd/seed). Test data only.
const vendor = {
  email: "owner@group.example",
  password: process.env.SEED_VENDOR_PASSWORD || "shop-demo-2026",
}

test.beforeAll(() => {
  expect(branchId, "E2E_BRANCH_ID is set by scripts/e2e.sh").not.toBe("")
})

// Fills the basket and checks out for delivery. Ends on the fake payment
// page; returns nothing, the caller picks what the card does.
async function checkout(page: Page, name: string) {
  await page.goto("/shop")
  const add = page.getByRole("button", { name: /^Add .* to basket$/ })
  // Four items clears the £20 delivery minimum.
  for (let i = 0; i < 4; i++) await add.nth(i).click()
  await expect(
    page.getByRole("button", { name: "Open basket, 4 items" })
  ).toBeVisible()

  await page.goto("/checkout")
  await page.getByRole("radio", { name: /^Delivery/ }).check()
  // The first day shown always has a free slot.
  await page
    .getByRole("radiogroup", { name: "Time" })
    .locator("[role=radio]:enabled")
    .first()
    .click()
  await page.getByLabel("Full name").fill(name)
  await page.getByLabel("Email").fill("e2e@test.example")
  await page.getByLabel("Phone").fill("07700900123")
  await page.getByLabel("Postcode").fill("E15 1NQ")
  await page.getByLabel("Town / city").fill("London")
  await page.getByLabel("Address line 1").fill("1 Test Street")
  await page.getByRole("checkbox", { name: /terms of sale/ }).check()
  await page.getByRole("button", { name: /Continue to payment/ }).click()
  await expect(page).toHaveTitle("Fake payment")
}

function orderIdFrom(page: Page) {
  const id = new URL(page.url()).pathname.split("/").pop()
  expect(id).toBeTruthy()
  return id!
}

async function vendorOrder(page: Page, orderId: string) {
  await page.goto("/vendor/login")
  await page.getByLabel("Email").fill(vendor.email)
  await page.getByLabel("Password").fill(vendor.password)
  await page.getByRole("button", { name: "Sign in" }).click()
  await page.waitForURL((url) => !url.pathname.startsWith("/vendor/login"))
  await page.goto(`/vendor/${branchId}/orders/${orderId}`)
}

// The innermost card titled "Payment" (cards nest, so take the last match).
function paymentCard(page: Page) {
  return page
    .locator("[data-slot=card]", {
      has: page.getByText("Payment", { exact: true }),
    })
    .last()
}

test("pay, shop accepts and marks ready, card is charged", async ({ page }) => {
  await checkout(page, "E2E Paid")
  await page.getByRole("button", { name: /^Pay / }).click()

  await expect(page.getByText("Order sent to the shop")).toBeVisible()
  // The basket that paid is emptied.
  await expect(
    page.getByRole("button", { name: "Open basket, 0 items" })
  ).toBeVisible()
  const orderId = orderIdFrom(page)

  await vendorOrder(page, orderId)
  await expect(paymentCard(page).getByText("Card held")).toBeVisible()
  await page.getByRole("button", { name: "Accept" }).click()
  await page.getByRole("button", { name: "Start picking" }).click()
  await page.getByRole("button", { name: "Mark ready" }).click()

  // The capture runs in the background; the page must pick it up unaided.
  await expect(paymentCard(page).getByText("Paid")).toBeVisible()
})

test("declined card can try again and pay", async ({ page }) => {
  await checkout(page, "E2E Declined")
  await page.getByRole("button", { name: "Decline the card" }).click()

  await expect(page.getByRole("button", { name: "Try again" })).toBeVisible()
  // Nothing was paid, so the basket stays.
  await expect(
    page.getByRole("button", { name: "Open basket, 4 items" })
  ).toBeVisible()

  await page.getByRole("button", { name: "Try again" }).click()
  await expect(page).toHaveTitle("Fake payment")
  await page.getByRole("button", { name: /^Pay / }).click()
  await expect(page.getByText("Order sent to the shop")).toBeVisible()
  await expect(
    page.getByRole("button", { name: "Open basket, 0 items" })
  ).toBeVisible()
})

test("shop rejects, the hold is released", async ({ page }) => {
  await checkout(page, "E2E Rejected")
  await page.getByRole("button", { name: /^Pay / }).click()
  await expect(page.getByText("Order sent to the shop")).toBeVisible()
  const orderId = orderIdFrom(page)

  await vendorOrder(page, orderId)
  await page.getByRole("button", { name: "Reject" }).click()
  const dialog = page.getByRole("alertdialog")
  await dialog.getByRole("textbox").fill("E2E: out of stock")
  await dialog.getByRole("button", { name: "Reject" }).click()

  await expect(paymentCard(page).getByText("Hold released")).toBeVisible()
})
