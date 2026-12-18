// Server-only values - none of these are NEXT_PUBLIC_, so they never reach
// the browser. The vendor and admin portals sign people in with their own
// accounts, so the frontend never needs the backend's ADMIN_API_KEY.
export const config = {
  api: {
    baseUrl: process.env.BASE_URL,
    // One key for every store (the API's STOREFRONT_API_KEY); each request
    // names its store with X-Store-Host.
    storefrontKey: process.env.STOREFRONT_KEY,
  },
}
