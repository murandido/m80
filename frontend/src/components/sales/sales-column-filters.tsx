"use client"

import { useMemo, useState } from "react"
import { ArrowUpDown, Check, ListFilter, Search } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { formatCurrencyBRL } from "@/lib/currency"
import { NO_CLIENT } from "@/app/dashboard/sales/period-params"
import { useComboboxNavigation } from "@/hooks/use-combobox-navigation"
import { normalizeSearch } from "@/lib/search"
import { cn } from "@/lib/utils"
import type { Client } from "@/schemas/client"

interface FilterTriggerProps {
  active: boolean
  // Set on the narrow layout, which has no column header to hang an icon on: the filter
  // becomes a labelled button above the cards instead.
  label?: string
  name: string
}

function FilterTrigger({ active, label, name, ...props }: FilterTriggerProps) {
  if (label) {
    return (
      <Button
        type="button"
        variant="outline"
        size="sm"
        className={cn("font-normal", active && "border-slate-400 bg-slate-100")}
        {...props}
      >
        <ListFilter className="h-4 w-4" />
        {label}
      </Button>
    )
  }
  return (
    <button
      type="button"
      aria-label={`Filtrar por ${name}`}
      className={cn(
        "inline-flex h-5 w-5 items-center justify-center rounded-sm transition-colors",
        active
          ? "bg-slate-300 text-slate-700"
          : "text-slate-300 hover:text-slate-500",
      )}
      {...props}
    >
      <ListFilter className="h-3.5 w-3.5" />
    </button>
  )
}

interface ClientColumnFilterProps {
  clients: Client[]
  // The chosen client ids, NO_CLIENT among them for "Sem cliente registrado". Empty means
  // every client.
  value: string[]
  onChange: (clientIds: string[]) => void
  label?: string
  // What each client owes, by client id. Null (could not be read) draws no dots. A client
  // missing from the map has no sale, so nothing is owed.
  owedCents: Record<string, number> | null
}

type ClientSortOrder = "alphabetical" | "debtors"

const SORT_LABELS: Record<ClientSortOrder, string> = {
  alphabetical: "Ordem alfabética",
  debtors: "Devedores primeiro",
}

// A coloured dot after the name: red when something is still to come in, green when
// everything is paid. The amount is in the tooltip so the operator never has to click.
// Clicking a red dot copies the message the operator sends the client, so the amount never
// has to be retyped. The asterisks are WhatsApp's bold.
async function copyOwedMessage(owedCents: number) {
  const message = `*Segue o saldo de emissões pendentes até o momento: ${formatCurrencyBRL(owedCents)}*`
  try {
    await navigator.clipboard.writeText(message)
    toast.success("Mensagem de cobrança copiada.")
  } catch {
    toast.error("Não foi possível copiar para a área de transferência.")
  }
}

function DebtDot({ owedCents }: { owedCents: number }) {
  const owing = owedCents > 0
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <span
          role="img"
          aria-label={
            owing ? "Cliente com saldo devedor" : "Cliente sem saldo devedor"
          }
          // The dot sits inside the option's button: stopping the click keeps copying from
          // also ticking the client.
          onClick={
            owing
              ? (event) => {
                  event.stopPropagation()
                  void copyOwedMessage(owedCents)
                }
              : undefined
          }
          className={cn(
            "h-2.5 w-2.5 shrink-0 rounded-full",
            owing ? "cursor-pointer bg-red-500" : "bg-emerald-500",
          )}
        />
      </TooltipTrigger>
      <TooltipContent side="right">
        {owing
          ? `Deve ${formatCurrencyBRL(owedCents)} · clique para copiar a cobrança`
          : "Tudo pago"}
      </TooltipContent>
    </Tooltip>
  )
}

function matchesClient(client: Client, query: string): boolean {
  const needle = normalizeSearch(query)
  if (!needle) return true
  return (
    normalizeSearch(client.name).includes(needle) ||
    (client.phone ? normalizeSearch(client.phone).includes(needle) : false)
  )
}

const NO_CLIENT_LABEL = "Sem cliente registrado"

// Several clients at once, plus the sales nobody was linked to - the pile an operator goes
// through to link them. The popover stays open while picking, like AgencyMultiCombobox:
// closing after every tick would make choosing three clients three trips.
export function ClientColumnFilter({
  clients,
  value,
  onChange,
  label,
  owedCents,
}: ClientColumnFilterProps) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const [sortOrder, setSortOrder] = useState<ClientSortOrder>("alphabetical")

  // "Sem cliente registrado" sits first and is searchable by its own words, so typing
  // "sem" finds it the same way a name is found.
  const options = useMemo(() => {
    const noClient = matchesClient({ name: NO_CLIENT_LABEL } as Client, query)
      ? [
          {
            id: NO_CLIENT,
            name: NO_CLIENT_LABEL,
            phone: null as string | null,
            owed: null as number | null,
          },
        ]
      : []
    return [
      ...noClient,
      ...clients
        .filter((c) => matchesClient(c, query))
        .map((c) => ({
          id: c.id,
          name: c.name,
          phone: c.phone ?? null,
          owed: owedCents ? (owedCents[c.id] ?? 0) : null,
        }))
        .sort((a, b) => {
          // Debtors first, biggest debt on top; ties (and everyone else) fall back to the
          // alphabetical order, so the list never shuffles between equal debts.
          if (sortOrder === "debtors" && a.owed !== null && b.owed !== null) {
            const byDebt = Math.max(b.owed, 0) - Math.max(a.owed, 0)
            if (byDebt !== 0) return byDebt
          }
          return a.name.localeCompare(b.name, "pt-BR")
        }),
    ]
  }, [clients, query, owedCents, sortOrder])

  function toggle(id: string) {
    onChange(
      value.includes(id) ? value.filter((v) => v !== id) : [...value, id],
    )
  }

  const { activeIndex, listRef, handleKeyDown } = useComboboxNavigation({
    itemCount: options.length,
    resetKey: open ? query : null,
    onSelect: (index) => {
      const option = options[index]
      if (option) toggle(option.id)
    },
  })

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setQuery("")
      }}
    >
      <PopoverTrigger asChild>
        <FilterTrigger active={value.length > 0} label={label} name="cliente" />
      </PopoverTrigger>
      <PopoverContent className="w-72 p-2" align="center">
        <div className="mb-2 flex items-center gap-1.5">
          <div className="relative flex-1">
            <Search className="text-muted-foreground pointer-events-none absolute top-1/2 left-2 h-4 w-4 -translate-y-1/2" />
            <Input
              autoFocus
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={handleKeyDown}
              placeholder="Nome ou telefone"
              className="pl-8"
            />
          </div>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                type="button"
                variant="outline"
                size="icon"
                aria-label="Ordenar clientes"
                title={`Ordenar: ${SORT_LABELS[sortOrder]}`}
                className={cn(
                  sortOrder !== "alphabetical" &&
                    "border-slate-400 bg-slate-100",
                )}
              >
                <ArrowUpDown className="h-4 w-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              {(Object.keys(SORT_LABELS) as ClientSortOrder[])
                // Without balances there is no debtor to put first.
                .filter(
                  (order) => order === "alphabetical" || owedCents !== null,
                )
                .map((order) => (
                  <DropdownMenuItem
                    key={order}
                    onSelect={() => setSortOrder(order)}
                  >
                    <span className="flex-1">{SORT_LABELS[order]}</span>
                    {sortOrder === order && <Check className="h-4 w-4" />}
                  </DropdownMenuItem>
                ))}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
        <div ref={listRef} className="max-h-64 overflow-y-auto">
          {options.length === 0 && (
            <p className="text-muted-foreground px-2 py-3 text-center text-sm">
              Nenhum cliente encontrado.
            </p>
          )}
          {options.map((option, index) => {
            const checked = value.includes(option.id)
            return (
              <button
                key={option.id}
                type="button"
                role="option"
                aria-selected={checked}
                onClick={() => toggle(option.id)}
                className={cn(
                  "hover:bg-accent flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm",
                  index === activeIndex && "bg-slate-200",
                  option.id === NO_CLIENT && "italic",
                )}
              >
                <span
                  className={cn(
                    "flex h-4 w-4 shrink-0 items-center justify-center rounded-sm border",
                    checked
                      ? "border-slate-800 bg-slate-800 text-slate-50"
                      : "border-slate-300",
                  )}
                >
                  {checked && <Check className="h-3 w-3" />}
                </span>
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate">{option.name}</span>
                  {option.phone && (
                    <span className="text-muted-foreground truncate text-xs">
                      {option.phone}
                    </span>
                  )}
                </span>
                {option.owed !== null && <DebtDot owedCents={option.owed} />}
              </button>
            )
          })}
        </div>
        {value.length > 0 && (
          <button
            type="button"
            onClick={() => onChange([])}
            className="hover:bg-accent mt-2 w-full rounded-sm px-2 py-1.5 text-left text-sm text-slate-500"
          >
            Limpar seleção (todos os clientes)
          </button>
        )}
      </PopoverContent>
    </Popover>
  )
}

// "paid" as the backend reads it: sales.paid, which is false for a partly paid sale too -
// "A Pagar" here means everything that still has money to come in.
const STATUS_OPTIONS = [
  { value: "", label: "Todas" },
  { value: "true", label: "Pago" },
  { value: "false", label: "A Pagar" },
] as const

interface StatusColumnFilterProps {
  value: string
  onChange: (paid: string) => void
  label?: string
}

export function StatusColumnFilter({
  value,
  onChange,
  label,
}: StatusColumnFilterProps) {
  const [open, setOpen] = useState(false)

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <FilterTrigger active={value !== ""} label={label} name="situação" />
      </PopoverTrigger>
      <PopoverContent className="w-44 p-1" align="center">
        {STATUS_OPTIONS.map((option) => (
          <button
            key={option.value || "all"}
            type="button"
            onClick={() => {
              onChange(option.value)
              setOpen(false)
            }}
            className="hover:bg-accent flex w-full items-center justify-between rounded-sm px-2 py-1.5 text-sm"
          >
            {option.label}
            {value === option.value && <Check className="h-4 w-4" />}
          </button>
        ))}
      </PopoverContent>
    </Popover>
  )
}
