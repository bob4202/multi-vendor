import type { Metadata } from "next"

import { PageHeader } from "@/components/common/page-header"
import { Stepper } from "@/components/common/stepper"
import { setupStepper } from "@/components/admin/setup-steps"
import { VendorForm } from "@/components/admin/vendor-form"

export const metadata: Metadata = { title: "Onboard a vendor" }

export default function NewVendorPage() {
  return (
    <div className="flex w-full max-w-3xl flex-col gap-6">
      <PageHeader className="mb-0" title="Onboard a vendor" />
      <Stepper steps={setupStepper([], 0)} />
      <VendorForm />
    </div>
  )
}
