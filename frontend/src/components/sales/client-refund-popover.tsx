"use client"

import { useState } from "react"
import { toast } from "sonner"
import { createClientRefundAction } from "@/actions/sale"
import { Button } from "@/components/ui/button"
import { DateInput } from "@/components/ui/date-input"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Spinner } from "@/components/ui/spinner"
import { formatCurrencyBRL, parseCurrencyBRLInput } from "@/lib/currency"

export interface ClientRefundRecorded {
  client_refund_id: string
  credit_cents: number
  amount_cents: number
}

interface ClientRefundPopoverProps {
  clientId: string
  clientName: string | undefined
  // What the field opens with: the client's credit from the footer, or what went back on
  // the cancelled line from its shortcut.
  defaultAmountCents: number
  // The cancelled line the money came from. Informational: it makes the line read
  // "devolvido" and moves no balance.
  saleId?: string
  // The table owns the confirmation, which is also what offers the undo.
  onRecorded: (result: ClientRefundRecorded) => void
  // The element that opens the popover.
  children: React.ReactNode
}

function today(): string {
  return new Date().toLocaleDateString("en-CA", { timeZone: "America/Sao_Paulo" })
}

// Money the agency handed back to a client. It leaves the client's credit and touches no
// sale: the surplus of a cancelled ticket was already moved to credit, and this is the
// other way out of it, besides spending it on another ticket.
export function ClientRefundPopover({
  clientId,
  clientName,
  defaultAmountCents,
  saleId,
  onRecorded,
  children,
}: ClientRefundPopoverProps) {
  const [open, setOpen] = useState(false)
  const [amount, setAmount] = useState("")
  const [paidOn, setPaidOn] = useState(today())
  const [note, setNote] = useState("")
  const [busy, setBusy] = useState(false)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      setAmount(defaultAmountCents > 0 ? (defaultAmountCents / 100).toFixed(2).replace(".", ",") : "")
      setPaidOn(today())
      setNote("")
    }
  }

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault()
    const amountCents = parseCurrencyBRLInput(amount)
    if (amountCents === null || amountCents <= 0) {
      toast.error("Informe quanto foi devolvido.")
      return
    }
    if (!paidOn) {
      toast.error("Informe o dia da devolução.")
      return
    }

    setBusy(true)
    const response = await createClientRefundAction({
      client_id: clientId,
      amount_cents: amountCents,
      paid_on: paidOn,
      ...(note.trim() ? { note: note.trim() } : {}),
      ...(saleId ? { sale_id: saleId } : {}),
    })
    setBusy(false)

    if ("error" in response) {
      toast.error(response.error)
      return
    }

    setOpen(false)
    onRecorded({ ...response.result, amount_cents: amountCents })
  }

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger asChild>{children}</PopoverTrigger>
      <PopoverContent className="w-72 p-3" align="center">
        <form onSubmit={(event) => void handleSubmit(event)} className="flex flex-col gap-3">
          <p className="text-sm">
            Quanto foi devolvido a <span className="font-medium">{clientName ?? "o cliente"}</span>?
          </p>
          <div className="flex flex-col gap-1">
            <Label htmlFor="client-refund-amount" className="text-xs text-slate-500">
              Valor devolvido (R$)
            </Label>
            <Input
              id="client-refund-amount"
              autoFocus
              value={amount}
              onChange={(event) => setAmount(event.target.value)}
              placeholder="Ex: 800,00"
              inputMode="decimal"
              className="bg-slate-100"
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="client-refund-day" className="text-xs text-slate-500">
              Devolvido em
            </Label>
            <DateInput
              id="client-refund-day"
              value={paidOn}
              onChange={setPaidOn}
              className="[&_input]:bg-slate-100"
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="client-refund-note" className="text-xs text-slate-500">
              Observação (opcional)
            </Label>
            <Input
              id="client-refund-note"
              value={note}
              onChange={(event) => setNote(event.target.value)}
              placeholder="Ex: Pix de 01/12"
              className="bg-slate-100"
            />
          </div>
          <p className="text-muted-foreground text-xs">
            Tira o valor do crédito do cliente e não mexe no saldo de nenhuma emissão. Não passa
            do crédito disponível. Dá para desfazer pelo Histórico.
          </p>
          <Button type="submit" disabled={busy} className="bg-slate-800 hover:bg-slate-900">
            {busy && <Spinner className="h-4 w-4" />}
            Registrar devolução
          </Button>
        </form>
      </PopoverContent>
    </Popover>
  )
}

export function summarizeClientRefund(result: ClientRefundRecorded): string {
  return `${formatCurrencyBRL(result.amount_cents)} devolvidos · crédito do cliente: ${formatCurrencyBRL(result.credit_cents)}`
}
