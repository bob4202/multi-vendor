"use client"

import { useState, useTransition } from "react"
import { ExternalLink, Loader2, TriangleAlert } from "lucide-react"
import { toast } from "sonner"

import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { updatePaymentConnectionAction } from "@/lib/vendor/actions"

type Errors = { secret_key?: string; form?: string }

// Connect a payment key, or replace the current one. Owner only (the page
// hides it, the API enforces it). The key lives only in this component's
// state until it's sent, and is cleared on success and on close.
function ConnectPaymentDialog({
  providers,
  replacing,
}: {
  providers: { value: string; label: string }[]
  replacing: boolean
}) {
  const [open, setOpen] = useState(false)
  const [provider, setProvider] = useState(providers[0].value)
  const [secretKey, setSecretKey] = useState("")
  const [errors, setErrors] = useState<Errors>({})
  const [pending, startTransition] = useTransition()

  function changeOpen(next: boolean) {
    if (pending) return
    setOpen(next)
    setSecretKey("")
    setErrors({})
  }

  function submit(e: React.FormEvent) {
    e.preventDefault()
    startTransition(async () => {
      const res = await updatePaymentConnectionAction(provider, secretKey)
      if (res.ok) {
        setSecretKey("")
        setOpen(false)
        toast.success(
          res.data.live
            ? "Card payments are on"
            : "Connected with a test key: no real money is taken"
        )
        return
      }
      // A secret_key issue goes under the field. 409, 502 and provider
      // issues have no field to sit under, so they go above the form.
      const keyIssue = res.issues.find((i) => i.field === "secret_key")
      const otherIssue = res.issues.find((i) => i.field !== "secret_key")
      setErrors({
        secret_key: keyIssue?.message,
        form:
          otherIssue?.message ?? (res.issues.length ? undefined : res.error),
      })
    })
  }

  return (
    <>
      <Button
        variant={replacing ? "outline" : "default"}
        onClick={() => changeOpen(true)}
      >
        {replacing ? "Replace key" : "Connect Stripe"}
      </Button>

      <Dialog open={open} onOpenChange={changeOpen}>
        <DialogContent className="sm:max-w-md">
          <form onSubmit={submit} className="flex flex-col gap-4">
            <DialogHeader>
              <DialogTitle>
                {replacing ? "Replace payment key" : "Connect card payments"}
              </DialogTitle>
              <DialogDescription>
                {replacing
                  ? "The new key takes over straight away. Orders already paid finish on the old one."
                  : "Customers pay by card, into your own Stripe account."}
              </DialogDescription>
            </DialogHeader>

            {errors.form && (
              <Alert variant="destructive">
                <TriangleAlert />
                <AlertDescription>{errors.form}</AlertDescription>
              </Alert>
            )}

            {providers.length > 1 && (
              <Field>
                <FieldLabel htmlFor="payment-provider">Provider</FieldLabel>
                <Select
                  items={providers}
                  value={provider}
                  onValueChange={(v) => v && setProvider(v)}
                >
                  <SelectTrigger id="payment-provider" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {providers.map((p) => (
                      <SelectItem key={p.value} value={p.value}>
                        {p.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            )}

            <Field data-invalid={!!errors.secret_key || undefined}>
              <FieldLabel htmlFor="payment-secret-key">Secret key</FieldLabel>
              <Input
                id="payment-secret-key"
                type="password"
                autoComplete="off"
                spellCheck={false}
                className="font-mono"
                placeholder="rk_live_…"
                value={secretKey}
                disabled={pending}
                aria-invalid={!!errors.secret_key || undefined}
                onChange={(e) => {
                  setSecretKey(e.target.value)
                  setErrors({})
                }}
              />
              {errors.secret_key && (
                <FieldError>{errors.secret_key}</FieldError>
              )}
              <FieldDescription>
                Use a <strong>restricted key</strong> (rk_…) with write access
                to Checkout Sessions, PaymentIntents, Refunds and Webhook
                Endpoints.{" "}
                <a
                  href="https://dashboard.stripe.com/apikeys"
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-0.5 underline underline-offset-2"
                >
                  Stripe API keys
                  <ExternalLink className="size-3" />
                </a>
              </FieldDescription>
            </Field>

            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                disabled={pending}
                onClick={() => changeOpen(false)}
              >
                Cancel
              </Button>
              <Button type="submit" disabled={pending || !secretKey.trim()}>
                {pending && <Loader2 className="animate-spin" />}
                {pending ? "Checking with Stripe…" : "Connect"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}

export { ConnectPaymentDialog }
