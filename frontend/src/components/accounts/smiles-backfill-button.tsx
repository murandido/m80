"use client"

import { useState, useTransition } from "react"
import { useRouter } from "next/navigation"
import { toast } from "sonner"
import { History, Loader2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { DateInput } from "@/components/ui/date-input"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { backfillSmilesStatementAction } from "@/actions/statement"
import { todayYmd } from "@/lib/date-range"

// The ticker only ever reads the last month, so older history has to be asked for by hand.
export function SmilesBackfillButton({ accountId }: { accountId: string }) {
  const router = useRouter()
  const [open, setOpen] = useState(false)
  const [from, setFrom] = useState(() => `${todayYmd().slice(0, 4)}-01-01`)
  const [isReading, startReading] = useTransition()

  function backfill() {
    startReading(async () => {
      const result = await backfillSmilesStatementAction(accountId, from)
      if ("error" in result) {
        toast.error(result.error)
        return
      }
      toast.success(`Extrato relido: ${result.lines} movimentações no período.`)
      setOpen(false)
      router.refresh()
    })
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !isReading && setOpen(next)}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          <History className="mr-1 h-4 w-4" />
          Reler histórico
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Reler o extrato da Smiles</DialogTitle>
          <DialogDescription>
            Busca na Smiles tudo desde a data escolhida até hoje e substitui as linhas gravadas
            nesse período. Nenhum lote é criado.
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-2">
          <Label htmlFor="smiles-backfill-from">Desde</Label>
          <DateInput
            id="smiles-backfill-from"
            value={from}
            onChange={setFrom}
            max={todayYmd()}
            disabled={isReading}
          />
        </div>
        <DialogFooter>
          <Button onClick={backfill} disabled={isReading || !from}>
            {isReading && <Loader2 className="mr-1 h-4 w-4 animate-spin" />}
            Reler extrato
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
