import "server-only"

import { headers } from "next/headers"

// The address the browser used for this request. Behind a proxy that's
// x-forwarded-host (the first one, if a chain of proxies added several).
async function requestHost() {
  const h = await headers()
  const host = h.get("x-forwarded-host") ?? h.get("host") ?? "localhost:3000"
  return host.split(",")[0].trim().toLowerCase()
}

function isLocal(hostname: string) {
  return (
    hostname === "localhost" ||
    hostname.endsWith(".localhost") ||
    hostname.startsWith("127.") ||
    hostname === "[::1]"
  )
}

// The store this request is for: the host name without the port. One app
// serves every store; the API picks the branch whose storefront URL has this
// host (X-Store-Host).
export async function storeHost() {
  return (await requestHost()).replace(/:\d+$/, "")
}

// This site's own origin, e.g. https://leeds.example.com, for links that
// must come back here (payment pages, invite links).
export async function siteOrigin() {
  const host = await requestHost()
  const proto =
    (await headers()).get("x-forwarded-proto") ??
    (isLocal(host.replace(/:\d+$/, "")) ? "http" : "https")
  return `${proto}://${host}`
}
