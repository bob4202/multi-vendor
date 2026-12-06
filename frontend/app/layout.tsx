import type { Metadata } from "next"
import { Figtree, Fraunces, Geist_Mono } from "next/font/google"

import "./globals.css"
import { CartProvider } from "@/components/cart/cart-provider"
import { ThemeProvider } from "@/components/theme-provider"
import { config } from "@/lib/config"
import { cn } from "@/lib/utils"

const fontSans = Figtree({ subsets: ["latin"], variable: "--font-sans" })

// Headings: a soft, warm serif, like a shop sign.
const fontSerif = Fraunces({
  subsets: ["latin"],
  variable: "--font-serif",
  axes: ["SOFT", "opsz"],
})

const fontMono = Geist_Mono({
  subsets: ["latin"],
  variable: "--font-mono",
})

export const metadata: Metadata = {
  title: {
    default: "Grocery Shop",
    template: "%s | Grocery Shop",
  },
  description: "Fresh groceries from your local shop.",
}

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode
}>) {
  return (
    <html
      lang="en"
      suppressHydrationWarning
      className={cn(
        "antialiased",
        fontMono.variable,
        fontSerif.variable,
        "font-sans",
        fontSans.variable
      )}
    >
      <body>
        <ThemeProvider>
          <CartProvider branchId={config.api.branchId ?? "default"}>
            {children}
          </CartProvider>
        </ThemeProvider>
      </body>
    </html>
  )
}
