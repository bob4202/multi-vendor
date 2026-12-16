"use client"

import { useState, useTransition } from "react"
import { Loader2 } from "lucide-react"
import { toast } from "sonner"

import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { disconnectPaymentAccountAction } from "@/lib/vendor/actions"

// Disconnect the payment account, after a confirmation. Owner only.
function DisconnectPaymentButton() {
  const [confirming, setConfirming] = useState(false)
  const [pending, startTransition] = useTransition()

  function disconnect() {
    startTransition(async () => {
      const res = await disconnectPaymentAccountAction()
      setConfirming(false)
      if (res.ok) toast.success("Card payments are off")
      else toast.error(res.error)
    })
  }

  return (
    <>
      {/* Sits left of the Stripe button, pushed apart and in red, so the
          two are never mistaken for each other. */}
      <Button
        variant="ghost"
        className="mr-auto text-destructive hover:bg-destructive/10 hover:text-destructive"
        onClick={() => setConfirming(true)}
      >
        Disconnect
      </Button>
      <AlertDialog
        open={confirming}
        onOpenChange={(open) => !pending && setConfirming(open)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Disconnect card payments?</AlertDialogTitle>
            <AlertDialogDescription>
              Customers can&apos;t place orders at any of your branches until
              you connect Stripe again. Orders already paid still finish as
              normal.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={pending}>Cancel</AlertDialogCancel>
            <Button
              variant="destructive"
              disabled={pending}
              onClick={disconnect}
            >
              {pending && <Loader2 className="animate-spin" />}
              Disconnect
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

export { DisconnectPaymentButton }
