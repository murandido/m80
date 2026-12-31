"use client"

import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useTransition } from "react"
import { defaultRangeExtractor, useVirtualizer, type Range } from "@tanstack/react-virtual"
import { usePathname, useRouter, useSearchParams } from "next/navigation"
import { toast } from "sonner"
import { ListFilter } from "lucide-react"
import { ClientCombobox } from "@/components/clients/client-combobox"
import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card"
import { Skeleton } from "@/components/ui/skeleton"
import {
  ClientPaymentPopover,
  summarizeClientPayment,
  type ClientPaymentRecorded,
} from "@/components/sales/client-payment-popover"
import { ClientPaymentsHistoryPopover } from "@/components/sales/client-payments-history-popover"
import {
  ClientRefundPopover,
  summarizeClientRefund,
  type ClientRefundRecorded,
} from "@/components/sales/client-refund-popover"
import { SaleNoteCell } from "@/components/sales/sale-note-cell"
import {
  SaleStatusButton,
  saleStatus,
  STATUS_RULE,
} from "@/components/sales/sale-status-button"
import {
  ClientColumnFilter,
  StatusColumnFilter,
} from "@/components/sales/sales-column-filters"
import {
  createSalePaymentAction,
  deleteSalePaymentAction,
  undoClientPaymentAction,
  undoClientRefundAction,
  updateSaleAction,
} from "@/actions/sale"
import { SALES_PAGE_SIZE, useSalesWindow } from "@/components/sales/use-sales-window"
import { createClientAction } from "@/actions/client"
import {
  parseClientIds,
  serializeClientIds,
  singleClientId,
} from "@/app/dashboard/sales/period-params"
import { formatCurrencyBRL, parseCurrencyBRLInput } from "@/lib/currency"
import { todayYmd } from "@/lib/date-range"
import { cn } from "@/lib/utils"
import type { Agency } from "@/schemas/agency"
import type { Client } from "@/schemas/client"
import type { Sale } from "@/schemas/sale"

interface SalesClientsTableProps {
  // The listing's filter query, as the page resolved it. The table asks the server for the
  // window of it on screen - see useSalesWindow.
  query: string
  clients: Client[]
  // The agency the list shows. A client created from a row belongs to it, since a sale
  // and its client share an agency.
  agencyId: string
  // The column filters, as the server applied them. clientFilter is client_ids as the URL
  // carries it: comma-separated, possibly with NO_CLIENT.
  clientFilter: string
  paidFilter: string
  // The filtered client's credit, when exactly one client is filtered and it could be read.
  clientCreditCents: number | null
  // What each client owes over their whole history, by client id; null when unreadable.
  // Only the client filter's dots use it, so it ignores the period on screen.
  clientOwedCents: Record<string, number> | null
  // The period on screen, which the history across clients is narrowed to.
  dateFrom: string
  dateTo: string
  // For the client form inside the pickers. Only a dev sees and changes a client's agency.
  agencies: Agency[]
  viewerIsDev: boolean
}

// One grid for the header, every row and the footer, so the columns line up without a
// <table>. Below the breakpoint the same cells fall into a two-column card: the table
// needs about 900px, and the sidebar takes a good part of a laptop's width, which is why
// this is a container query on the table's own width and not a viewport breakpoint.
const ROW_GRID = cn(
  "grid grid-cols-2 gap-x-4 gap-y-2 px-3 py-3",
  "@4xl:grid-cols-[minmax(6rem,0.7fr)_minmax(6rem,0.7fr)_minmax(7rem,0.8fr)_minmax(11rem,1.4fr)_minmax(11rem,1.4fr)_minmax(11rem,1.4fr)] @4xl:items-center @4xl:py-2",
)
// Cells that take the card's full width below the breakpoint and one column above it.
const WIDE_CELL = "col-span-2 @4xl:col-span-1"

// Long enough to read the toast and reach its button; the sonner default (4s) was not.
const UNDO_TOAST_MS = 5000
// How far back Ctrl+Z reaches. The stack lives in the tab, so this only bounds memory.
const UNDO_LIMIT = 20

interface UndoEntry {
  id: number
  run: () => void
  // Names what the entry undoes when something else can undo it too - a client payment
  // undone from the history must leave the stack, or Ctrl+Z would undo it a second time.
  key?: string
}

// Ctrl+Z belongs to the field being typed in - the note, a combobox search, the amount of
// a payment. Only outside them does it undo the screen's last change.
function isEditable(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return (
    target.isContentEditable ||
    target.tagName === "INPUT" ||
    target.tagName === "TEXTAREA" ||
    target.tagName === "SELECT"
  )
}

function clientPaymentUndoKey(clientPaymentId: string): string {
  return `client-payment:${clientPaymentId}`
}

// What a row is estimated to take before it is measured. Rows grow with wrapping badges and
// become cards below the breakpoint, so every row is measured once it renders.
const ESTIMATED_ROW_PX = 53
// How close to either end of the loaded stretch, in rows, the next page is asked for.
const EDGE_ROWS = 30
// Rows drawn before the first page arrives - enough to fill the table's minimum height.
const INITIAL_LOADING_ROWS = 6

function formatDay(iso: string): string {
  return new Date(iso).toLocaleDateString("pt-BR")
}

export function SalesClientsTable({
  query,
  clients,
  agencyId,
  clientFilter,
  paidFilter,
  clientCreditCents,
  clientOwedCents,
  dateFrom,
  dateTo,
  agencies,
  viewerIsDev,
}: SalesClientsTableProps) {
  const router = useRouter()
  const pathname = usePathname()
  const searchParams = useSearchParams()
  const [, startTransition] = useTransition()
  const [savingIds, setSavingIds] = useState<Set<string>>(new Set())
  // The row whose client or note popover is open. Those popovers render in a portal, so
  // :focus-within on the row cannot tell that the row is the one being edited.
  const [editingSaleId, setEditingSaleId] = useState<string | null>(null)
  // Clients created from a row's combobox. The refresh that follows brings them in the
  // `clients` prop, but the combobox has to be able to show the new name immediately.
  const [createdClients, setCreatedClients] = useState<Client[]>([])
  // The footer's client. Starts on the filtered client, since filtering by one client and
  // then registering what they paid is the usual order.
  const [payingClientId, setPayingClientId] = useState(singleClientId(clientFilter))
  // The footer's client follows the filter when it changes. Adjusted during render rather
  // than by remounting the table on every filter change: a remount closes the client
  // filter's popover after each tick, and picking several clients is what it is for.
  const [followedFilter, setFollowedFilter] = useState(clientFilter)
  if (followedFilter !== clientFilter) {
    setFollowedFilter(clientFilter)
    setPayingClientId(singleClientId(clientFilter))
  }
  const selectedClientIds = useMemo(() => parseClientIds(clientFilter), [clientFilter])

  // Clients edited or deleted from a picker's form. The route refresh that follows brings the
  // register back, but the pickers have to show the change on the click.
  const [editedClients, setEditedClients] = useState<Record<string, Client>>({})
  const [deletedClientIds, setDeletedClientIds] = useState<Set<string>>(new Set())

  const clientOptions = useMemo(() => {
    const known = new Set(clients.map((c) => c.id))
    return [...clients, ...createdClients.filter((c) => !known.has(c.id))]
      .filter((c) => !deletedClientIds.has(c.id))
      .map((c) => editedClients[c.id] ?? c)
      // A dev moving a client to another agency takes it out of this agency's pickers.
      .filter((c) => c.agency_id === agencyId || c.agency_id === null)
  }, [clients, createdClients, editedClients, deletedClientIds, agencyId])

  // The list is a window over the server's listing: only the pages near what is on screen
  // are in memory, and only the rows on screen are in the DOM.
  const list = useSalesWindow(query)
  const total = list.total ?? 0
  const loaded = list.sales

  // The rows' own pickers also know the clients the loaded sales already carry. The client
  // register only comes back on a route refresh, and without a client filter this screen no
  // longer refreshes the route on every event: a client a colleague created and linked would
  // otherwise make its sale look unlinked here, inviting someone to create that client again.
  const rowClientOptions = useMemo(() => {
    const known = new Set(clientOptions.map((c) => c.id))
    const carried: Client[] = []
    for (const sale of loaded) {
      if (
        !sale.client_id ||
        !sale.client_name ||
        known.has(sale.client_id) ||
        deletedClientIds.has(sale.client_id)
      )
        continue
      known.add(sale.client_id)
      carried.push({
        id: sale.client_id,
        name: sale.client_name,
        phone: null,
        agency_id: agencyId,
        created_at: "",
        updated_at: "",
      })
    }
    return carried.length === 0 ? clientOptions : [...clientOptions, ...carried]
  }, [clientOptions, loaded, agencyId, deletedClientIds])

  const scrollRef = useRef<HTMLDivElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  // The sale whose amount is being typed. Its draft lives in the row, so the row has to stay
  // mounted - and its page held - while it is edited, wherever the scroll goes.
  const [draftingSaleId, setDraftingSaleId] = useState<string | null>(null)

  const virtualizer = useVirtualizer({
    // Only the stretch in memory: the scroll is that stretch, like a chat history.
    count: loaded.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ESTIMATED_ROW_PX,
    // Keyed by sale, so a row keeps its measured height when pages come in above it.
    getItemKey: (index) => loaded[index]?.id ?? index,
    // Rows mounted above and below the screen, so a quick flick finds them already there.
    overscan: 20,
    // Rows start below the sticky header and the loading rows on top, in the same scroll
    // container.
    scrollMargin: listRef.current?.offsetTop ?? 0,
    rangeExtractor: useCallback(
      (range: Range) => {
        const indexes = defaultRangeExtractor(range)
        for (const id of [draftingSaleId, editingSaleId]) {
          const keep = id ? loaded.findIndex((sale) => sale.id === id) : -1
          if (keep !== -1 && !indexes.includes(keep)) indexes.push(keep)
        }
        return indexes.sort((a, b) => a - b)
      },
      [draftingSaleId, editingSaleId, loaded],
    ),
  })
  const virtualRows = virtualizer.getVirtualItems()

  const { protect, loadOlder, loadNewer } = list
  useEffect(() => {
    protect([draftingSaleId, editingSaleId].filter((id): id is string => Boolean(id)))
  }, [draftingSaleId, editingSaleId, protect])

  // Like a chat: reaching the top of the stretch brings the page before it in; reaching
  // the bottom, the page after. A little ahead of the edge, so the rows are usually there
  // before the scroll gets to them.
  const firstVisible = virtualRows[0]?.index
  const lastVisible = virtualRows[virtualRows.length - 1]?.index
  // Off until the list has settled at its newest sale: before that jump the top rows are
  // the ones on screen, and they would pull older pages in for nothing.
  const [settledFor, setSettledFor] = useState<string | null>(null)
  const settled = settledFor === query
  useEffect(() => {
    if (!settled || firstVisible === undefined || lastVisible === undefined) return
    if (list.hasOlder && firstVisible < EDGE_ROWS) loadOlder()
    if (list.hasNewer && lastVisible > loaded.length - EDGE_ROWS) loadNewer()
  }, [settled, firstVisible, lastVisible, loaded.length, list.hasOlder, list.hasNewer, loadOlder, loadNewer])

  // Pages coming in above (or leaving from the top) move every row down (or up). The row
  // the operator is looking at is put back where it was, so the reading never jumps - the
  // way a chat keeps its place while older messages load. The anchor is taken on every
  // scroll, before the change, and applied right after it renders.
  const anchor = useRef<{ id: string; offset: number } | null>(null)
  useEffect(() => {
    const element = scrollRef.current
    if (!element) return
    const take = () => {
      const top = element.scrollTop
      // The first row still on screen. Item positions already count the header above them.
      const chosen = virtualizer.getVirtualItems().find((row) => row.end > top)
      const sale = chosen ? loaded[chosen.index] : undefined
      anchor.current = chosen && sale ? { id: sale.id, offset: chosen.start - top } : null
    }
    take()
    element.addEventListener("scroll", take, { passive: true })
    return () => element.removeEventListener("scroll", take)
  }, [virtualizer, loaded])

  const shiftedFrom = useRef(list.firstIndex)
  useLayoutEffect(() => {
    if (shiftedFrom.current === list.firstIndex) return
    shiftedFrom.current = list.firstIndex
    const element = scrollRef.current
    const kept = anchor.current
    if (!element || !kept) return
    const index = loaded.findIndex((sale) => sale.id === kept.id)
    const measured = virtualizer.measurementsCache[index]
    if (measured) element.scrollTop = measured.start - kept.offset
  }, [list.firstIndex, loaded, virtualizer])

  // The list opens at its newest sale, once per filter, when the first stretch arrives.
  const anchoredFor = useRef<string | null>(null)
  useEffect(() => {
    if (loaded.length === 0 || anchoredFor.current === query) return
    anchoredFor.current = query
    // The first jump lands on estimated heights; as the rows there are measured, the end
    // moves. Jumping again over a few frames settles on the real bottom.
    const last = loaded.length - 1
    let frames = 0
    let handle = 0
    const settle = () => {
      virtualizer.scrollToIndex(last, { align: "end" })
      if (++frames < 6) handle = requestAnimationFrame(settle)
      else setSettledFor(query)
    }
    settle()
    return () => cancelAnimationFrame(handle)
  }, [loaded.length, query, virtualizer])

  // Every change made on this screen leaves a way back here: the toast's Desfazer and
  // Ctrl+Z take the same entry, so an undo never runs twice. Undoing does not push an
  // entry of its own - there is no redo.
  const undoStack = useRef<UndoEntry[]>([])
  const undoSequence = useRef(0)

  const undo = useCallback((id?: number): boolean => {
    const stack = undoStack.current
    const entry = id === undefined ? stack[stack.length - 1] : stack.find((e) => e.id === id)
    if (!entry) return false
    undoStack.current = stack.filter((e) => e.id !== entry.id)
    toast.dismiss(`undo-${entry.id}`)
    entry.run()
    return true
  }, [])

  function pushUndo(run: () => void, message?: string, key?: string) {
    const id = ++undoSequence.current
    undoStack.current = [...undoStack.current, { id, run, key }].slice(-UNDO_LIMIT)
    if (message) {
      toast(message, {
        id: `undo-${id}`,
        duration: UNDO_TOAST_MS,
        action: { label: "Desfazer", onClick: () => undo(id) },
      })
    }
  }

  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      const isUndo =
        (event.ctrlKey || event.metaKey) && !event.shiftKey && event.key.toLowerCase() === "z"
      if (!isUndo || isEditable(event.target)) return
      if (undo()) event.preventDefault()
    }
    window.addEventListener("keydown", handleKeyDown)
    return () => window.removeEventListener("keydown", handleKeyDown)
  }, [undo])

  // The URL is authoritative here (useStickyFilters puts remembered filters back into it
  // on arrival), so a column filter only has to change its own key.
  function setFilter(key: "client_ids" | "paid", value: string) {
    const params = new URLSearchParams(searchParams.toString())
    if (value) params.set(key, value)
    else params.delete(key)
    // The single client_id an older link carried is folded into client_ids on arrival; left
    // in the URL it would come back the moment the multi-select is emptied.
    params.delete("client_id")
    router.replace(`${pathname}?${params.toString()}`)
  }

  function trackEditing(saleId: string) {
    return (open: boolean) =>
      setEditingSaleId((current) => (open ? saleId : current === saleId ? null : current))
  }

  function markSaving(saleId: string, saving: boolean) {
    setSavingIds((prev) => {
      const next = new Set(prev)
      if (saving) next.add(saleId)
      else next.delete(saleId)
      return next
    })
  }

  function persist(
    sale: Sale,
    patch: Partial<Sale>,
    payload: Parameters<typeof updateSaleAction>[1],
    errorMessage: string,
    onSaved?: () => void,
  ) {
    markSaving(sale.id, true)
    // Written into the window before the round trip, so the row changes on the click. A
    // rejected update puts the fields it touched back the way they were.
    const before = Object.fromEntries(
      Object.keys(patch).map((key) => [key, sale[key as keyof Sale]]),
    ) as Partial<Sale>
    list.patchSale(sale.id, patch)

    startTransition(async () => {
      const result = await updateSaleAction(sale.id, payload)
      markSaving(sale.id, false)

      if ("error" in result && result.error) {
        list.patchSale(sale.id, before)
        toast.error(result.error || errorMessage)
        return
      }

      if ("sale" in result && result.sale) list.patchSale(sale.id, result.sale)
      onSaved?.()
      // A payment can move money between a client's sales, so the window is refetched in
      // place; the route refresh brings the client's credit.
      list.refresh()
      router.refresh()
    })
  }

  // Linking back to whoever the sale had before. No toast: linking is the most frequent
  // gesture here, and a toast on every one would bury the ones that matter.
  function undoLinkTo(sale: Sale) {
    const previous = { client_id: sale.client_id, client_name: sale.client_name }
    return (linked: Sale) => () =>
      persist(linked, previous, { client_id: previous.client_id }, "Erro ao desfazer.")
  }

  function handleClientChange(sale: Sale, clientId: string) {
    const client = clientOptions.find((c) => c.id === clientId)
    const patch = { client_id: clientId || null, client_name: client?.name ?? null }
    const undoLink = undoLinkTo(sale)
    persist(sale, patch, { client_id: clientId || null }, "Erro ao vincular cliente.", () =>
      pushUndo(undoLink({ ...sale, ...patch })),
    )
  }

  // A client fixed from a picker's form. The rows carry the client's name from the server, so
  // the window is refetched to show a rename on every sale of theirs.
  function handleClientSaved(client: Client) {
    setEditedClients((prev) => ({ ...prev, [client.id]: client }))
    toast.success("Cliente atualizado.")
    list.refresh()
    router.refresh()
  }

  // Deleting a client unlinks their sales on the server (ON DELETE SET NULL); the refetch
  // shows those rows back on "Vincular cliente...".
  function handleClientDeleted(clientId: string) {
    setDeletedClientIds((prev) => new Set(prev).add(clientId))
    if (payingClientId === clientId) setPayingClientId("")
    toast.success("Cliente excluído.")
    list.refresh()
    router.refresh()
  }

  const manageClients = {
    agencies,
    showAgency: viewerIsDev,
    onSaved: handleClientSaved,
    onDeleted: handleClientDeleted,
  }

  // Creating and linking are one gesture from the operator's point of view, so a failure
  // to create must not leave the row looking linked - the link is only attempted once the
  // client exists and has an id.
  function handleClientCreate(sale: Sale, name: string) {
    markSaving(sale.id, true)

    startTransition(async () => {
      const result = await createClientAction({ name, agency_id: agencyId })
      markSaving(sale.id, false)

      if ("error" in result) {
        toast.error(result.error)
        return
      }

      setCreatedClients((prev) => [...prev, result.client])
      const patch = { client_id: result.client.id, client_name: result.client.name }
      const undoLink = undoLinkTo(sale)
      persist(
        sale,
        patch,
        { client_id: result.client.id },
        "Cliente criado, mas não foi possível vinculá-lo à venda.",
        // Undo unlinks; the client just created stays in the register.
        () => pushUndo(undoLink({ ...sale, ...patch })),
      )
    })
  }

  // The optimistic patch only has to look right while the request is in flight; the
  // refresh brings the server's own arithmetic right after.
  function handleToggle(sale: Sale, paid: boolean) {
    // Going back to A Pagar clears only what the switch can take back - the sale's own
    // lines. Whatever a client payment put there stays, so the sale may land on partly
    // paid rather than open.
    const patch: Partial<Sale> = paid
      ? { paid: true, paid_cents: sale.paid_cents + sale.balance_cents, balance_cents: 0 }
      : {
          paid: false,
          paid_cents: sale.client_payment_cents,
          balance_cents: sale.amount_cents - sale.client_payment_cents,
        }
    const before: Partial<Sale> = {
      paid: sale.paid,
      paid_cents: sale.paid_cents,
      balance_cents: sale.balance_cents,
    }

    // A stray click here costs a payment line, so both directions offer the way back.
    // Undoing A Pagar records what was missing again in one line - the balance comes back
    // exactly, the individual lines it had do not.
    const message = paid
      ? `${sale.program_locator} marcada como paga`
      : `${sale.program_locator} voltou para A Pagar`
    persist(sale, patch, { paid }, "Erro ao atualizar o pagamento.", () =>
      pushUndo(
        () => persist({ ...sale, ...patch }, before, { paid: !paid }, "Erro ao desfazer."),
        message,
      ),
    )
  }

  // A cancelled sale that nothing was recorded on, but whose money did arrive: writes the
  // payment of the full price, so the part above the fee becomes the client's credit.
  function handleCountAsPaid(sale: Sale) {
    markSaving(sale.id, true)
    startTransition(async () => {
      const result = await createSalePaymentAction(sale.id, {
        amount_cents: sale.amount_cents - sale.received_cents,
        paid_on: todayYmd(),
        note: "Considerada paga após o cancelamento",
      })
      markSaving(sale.id, false)
      if ("error" in result) {
        toast.error(result.error)
        return
      }
      pushUndo(async () => {
        const undone = await deleteSalePaymentAction(sale.id, result.paymentId)
        if ("error" in undone) toast.error(undone.error)
        list.refresh()
        router.refresh()
      })
      list.refresh()
      router.refresh()
    })
  }

  // On a cancelled line the amount is what goes back to the client, and the fee kept is
  // whatever the sale received beyond it. The server works the fee out the same way; the
  // patch only keeps the row honest until its answer arrives.
  function handleRefundedAmount(sale: Sale, refundedCents: number) {
    const previousRefund = refundedOf(sale)
    if (refundedCents === previousRefund) return
    if (refundedCents > sale.received_cents) {
      toast.error("Não dá para devolver mais do que foi recebido.")
      return
    }
    const fee = sale.received_cents - refundedCents
    const patch: Partial<Sale> = {
      cancellation_fee_cents: fee,
      balance_cents: sale.balance_cents + (fee - sale.cancellation_fee_cents),
    }
    persist(sale, patch, { amount_cents: refundedCents }, "Erro ao salvar o valor.", () =>
      pushUndo(() =>
        persist(
          { ...sale, ...patch },
          {
            cancellation_fee_cents: sale.cancellation_fee_cents,
            balance_cents: sale.balance_cents,
          },
          { amount_cents: previousRefund },
          "Erro ao desfazer.",
        ),
      ),
    )
  }

  // The amount to receive, typed as a total. Undo types the previous total back.
  function handleAmount(sale: Sale, amountCents: number) {
    if (sale.cancelled_at) return handleRefundedAmount(sale, amountCents)
    if (amountCents === sale.amount_cents) return
    const previous = sale.amount_cents
    const delta = amountCents - sale.amount_cents
    const patch: Partial<Sale> = {
      amount_cents: amountCents,
      balance_cents: sale.balance_cents + delta,
      price_adjustment_cents: sale.price_adjustment_cents + delta,
    }
    persist(sale, patch, { amount_cents: amountCents }, "Erro ao salvar o valor.", () =>
      pushUndo(() =>
        persist(
          { ...sale, ...patch },
          {
            amount_cents: previous,
            balance_cents: sale.balance_cents,
            price_adjustment_cents: sale.price_adjustment_cents,
          },
          { amount_cents: previous },
          "Erro ao desfazer.",
        ),
      ),
    )
  }

  function handleNote(sale: Sale, note: string | null) {
    const previous = sale.note ?? null
    persist(sale, { note }, { note }, "Erro ao salvar a observação.", () =>
      pushUndo(() =>
        persist({ ...sale, note }, { note: previous }, { note: previous }, "Erro ao desfazer."),
      ),
    )
  }

  function undoClientPayment(clientPaymentId: string) {
    startTransition(async () => {
      const result = await undoClientPaymentAction(clientPaymentId)
      if ("error" in result) {
        toast.error(result.error)
        return
      }
      toast.success("Pagamento desfeito.")
      list.refresh()
      router.refresh()
    })
  }

  // The footer starts over after a payment: the next one is usually another client's, and
  // a client left selected is how it would land on the wrong one.
  function handleClientPaymentRecorded(result: ClientPaymentRecorded) {
    setPayingClientId("")
    list.refresh()
    router.refresh()
    pushUndo(
      () => undoClientPayment(result.client_payment_id),
      summarizeClientPayment(result),
      clientPaymentUndoKey(result.client_payment_id),
    )
  }

  // A refund takes money off the client's credit and touches no sale line beyond the one
  // it came from, so the window is refetched and the footer's credit follows the route.
  function handleClientRefundRecorded(result: ClientRefundRecorded) {
    list.refresh()
    router.refresh()
    pushUndo(async () => {
      const undone = await undoClientRefundAction(result.client_refund_id)
      if ("error" in undone) toast.error(undone.error)
      list.refresh()
      router.refresh()
    }, summarizeClientRefund(result))
  }

  function handleClientPaymentUndoneFromHistory(clientPaymentId: string) {
    const key = clientPaymentUndoKey(clientPaymentId)
    const entry = undoStack.current.find((e) => e.key === key)
    if (entry) {
      undoStack.current = undoStack.current.filter((e) => e.id !== entry.id)
      toast.dismiss(`undo-${entry.id}`)
    }
    list.refresh()
    router.refresh()
  }

  const payingClient = clientOptions.find((c) => c.id === payingClientId)

  // Only with one client filtered: summed over several, "what is owed" would be nobody's
  // debt. Signed, like the balance itself - a refund still to go back to the client lowers
  // what they owe, which is how the conversation with them goes.
  const filteredClientId = singleClientId(clientFilter)
  const filteredClient = clientOptions.find((c) => c.id === filteredClientId)
  // Summed by the server over the client's whole list, not the window on screen.
  const owedCents = list.owedCents

  return (
    <div className="@container flex flex-col gap-3">
      {/* The narrow layout has no header row to hang the column filters on. */}
      <div className="flex gap-2 @4xl:hidden">
        <ClientColumnFilter
          label="Cliente"
          clients={clientOptions}
          owedCents={clientOwedCents}
          value={selectedClientIds}
          onChange={(ids) => setFilter("client_ids", serializeClientIds(ids))}
        />
        <StatusColumnFilter
          label="Situação"
          value={paidFilter}
          onChange={(value) => setFilter("paid", value)}
        />
      </div>

      <div
        role="table"
        aria-label="Vendas por cliente"
        ref={scrollRef}
        // Always its own scroll container, in both layouts: the window is measured against it.
        className="max-h-[calc(100vh-17rem)] min-h-64 overflow-auto rounded-lg border bg-white"
      >
        <div
          role="row"
          className={cn(
            ROW_GRID,
            "sticky top-0 z-10 hidden border-b bg-slate-100 text-sm font-medium text-slate-900 @4xl:grid",
          )}
        >
          <span role="columnheader">Data</span>
          <span role="columnheader">Emissão</span>
          <span role="columnheader" className="text-center">
            Valor
          </span>
          <span role="columnheader" className="flex items-center justify-center gap-1.5">
            Cliente
            <ClientColumnFilter
              clients={clientOptions}
              owedCents={clientOwedCents}
              value={selectedClientIds}
              onChange={(ids) => setFilter("client_ids", serializeClientIds(ids))}
            />
          </span>
          <span role="columnheader" className="flex items-center justify-center gap-1.5">
            Situação
            <StatusColumnFilter
              value={paidFilter}
              onChange={(value) => setFilter("paid", value)}
            />
          </span>
          <span role="columnheader" className="text-center">
            Observação
          </span>
        </div>

        {list.error && (
          <p className="py-10 text-center text-sm text-red-700">
            Não foi possível carregar as vendas. Recarregue a página antes de marcar pagamentos.
          </p>
        )}

        {/* Rows kept after leaving the filter are on screen though the count is zero. */}
        {list.total === 0 && loaded.length === 0 && (
          <p className="text-muted-foreground py-10 text-center text-sm">
            Nenhuma venda no período selecionado.
          </p>
        )}

        {/* Older sales still to come: rows in the shape of the real ones, where they will
            appear, the way a chat shows its history loading above. */}
        {list.hasOlder && <LoadingRows />}

        <div
          ref={listRef}
          className="relative w-full"
          style={{ height: virtualizer.getTotalSize() }}
        >
        {virtualRows.map((virtualRow) => {
          const sale = loaded[virtualRow.index]
          if (!sale) return null
          const position = {
            position: "absolute" as const,
            top: 0,
            left: 0,
            width: "100%",
            transform: `translateY(${virtualRow.start - virtualizer.options.scrollMargin}px)`,
          }
          // The page that just came in above eases in instead of snapping into place.
          const justArrived =
            virtualRow.index < SALES_PAGE_SIZE && Date.now() - list.arrivedAt < 400

          const isSaving = savingIds.has(sale.id)
          const status = saleStatus(sale)
          const isCancelled = sale.cancelled_at !== null

          return (
            <div
              key={sale.id}
              data-index={virtualRow.index}
              ref={virtualizer.measureElement}
              style={position}
              role="row"
              className={cn(
                "border-b",
                // A row that just replaced its placeholder eases in rather than snapping.
                justArrived && "animate-in fade-in-0 duration-300",
                ROW_GRID,
                // A 3px rule down the left edge carries the status, so the column can be
                // swept vertically for the rows that still need somebody. Inset shadow
                // rather than a border so it cannot shift the cells by a pixel.
                "shadow-[inset_3px_0_0_0_var(--tw-shadow-color)]",
                STATUS_RULE[status],
                // Darker than the white rows around it, so the eye can follow the row the
                // pointer is on, and darker still while one of its popovers is open.
                "transition-colors hover:bg-slate-100",
                editingSaleId === sale.id && "bg-slate-300/60 hover:bg-slate-300/60",
                isSaving && "opacity-60",
              )}
            >
              <span
                role="cell"
                className="col-span-2 text-xs text-slate-500 @4xl:col-span-1 @4xl:text-sm"
              >
                {formatDay(sale.issued_at)}
              </span>
              <span
                role="cell"
                className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5 font-medium text-slate-900"
              >
                {/* Only the locator is struck through on a cancelled sale: the badges beside it
                    are still true. */}
                <span
                  className={cn(isCancelled && "text-muted-foreground line-through")}
                  title={isCancelled ? "Emissão cancelada" : undefined}
                >
                  {sale.program_locator}
                </span>
                {isCancelled && sale.cancellation_fee_cents > 0 && (
                  <span
                    className="rounded-full bg-slate-200 px-1.5 py-0.5 text-[10px] font-semibold tracking-wide text-slate-800 uppercase"
                    title="Multa e o que a companhia não devolveu, pagos pelo cliente"
                  >
                    retido
                  </span>
                )}
                {(sale.alteration_day || sale.adjustment_cents !== 0) && (
                  <span
                    className="rounded-full bg-amber-100 px-1.5 py-0.5 text-[10px] font-semibold tracking-wide text-amber-900 uppercase"
                    title={
                      sale.alteration_day
                        ? `Passagem alterada neste dia (emitida em ${formatDay(sale.issued_at)})`
                        : "Passagem alterada depois da emissão"
                    }
                  >
                    alteração
                  </span>
                )}
              </span>
              <AmountCell
                sale={sale}
                cancelled={isCancelled}
                disabled={isSaving}
                onCommit={(cents) => handleAmount(sale, cents)}
                onCountAsPaid={() => handleCountAsPaid(sale)}
                onRefunded={handleClientRefundRecorded}
                onDraftingChange={(drafting) =>
                  setDraftingSaleId(drafting ? sale.id : null)
                }
              />
              <div role="cell" className={WIDE_CELL}>
                <ClientCombobox
                  clients={rowClientOptions}
                  value={sale.client_id ?? ""}
                  onChange={(clientId) => handleClientChange(sale, clientId)}
                  onCreate={(name) => handleClientCreate(sale, name)}
                  onOpenChange={trackEditing(sale.id)}
                  manage={manageClients}
                  disabled={isSaving}
                  className="border-transparent"
                />
              </div>
              <div role="cell" className={WIDE_CELL}>
                <SaleStatusButton
                  sale={sale}
                  onToggle={(paid) => handleToggle(sale, paid)}
                  disabled={isSaving}
                />
              </div>
              <div role="cell" className={WIDE_CELL}>
                <SaleNoteCell
                  note={sale.note}
                  onSave={(note) => handleNote(sale, note)}
                  onOpenChange={trackEditing(sale.id)}
                  disabled={isSaving}
                />
              </div>
            </div>
          )
        })}
        </div>

        {/* Newer sales below the stretch, after scrolling back up a long way. */}
        {list.hasNewer && <LoadingRows />}

        {/* The first page on its way, after a navigation or a filter change. The same rows
            as the route's skeleton (SalesClientsTableSkeleton), so the screen goes straight
            from it to the sales instead of flashing an empty table in between. Below the
            list rather than above it: the virtualizer reads the list's offsetTop during
            render, and rows above it would be counted in the render where the sales land. */}
        {list.total === null && !list.error && (
          <LoadingRows count={INITIAL_LOADING_ROWS} />
        )}

        {filteredClientId && total > 0 && (
          <div
            role="row"
            className={cn(ROW_GRID, "bg-slate-200 text-sm font-medium text-slate-900")}
          >
            <span role="cell" className="col-span-2 @4xl:col-span-2">
              Total devido{filteredClient ? ` por ${filteredClient.name}` : ""}
            </span>
            <span
              role="cell"
              className={cn(
                "text-right font-semibold tabular-nums @4xl:text-center",
                owedCents > 0 ? "text-red-700" : "text-emerald-700",
              )}
            >
              {formatCurrencyBRL(owedCents)}
            </span>
            <span role="cell" className="col-span-2 text-xs font-normal text-slate-600 @4xl:col-span-3">
              {clientCreditCents !== null && clientCreditCents > 0 ? (
                <span className="flex flex-wrap items-center gap-x-2">
                  {`Crédito do cliente: ${formatCurrencyBRL(clientCreditCents)} (entra nas próximas emissões)`}
                  {filteredClientId && (
                    <ClientRefundPopover
                      clientId={filteredClientId}
                      clientName={filteredClient?.name}
                      defaultAmountCents={clientCreditCents}
                      onRecorded={handleClientRefundRecorded}
                    >
                      <button
                        type="button"
                        title="Já devolveu esse dinheiro ao cliente? Lance a devolução"
                        className="text-sky-700 underline-offset-2 hover:underline"
                      >
                        Devolver ao cliente
                      </button>
                    </ClientRefundPopover>
                  )}
                </span>
              ) : (
                "Soma do que falta receber em todas as emissões do filtro, descontadas as devoluções."
              )}
            </span>
          </div>
        )}

        {/* Sticky so the way to register what a client paid stays in reach however long
            the period's list is. */}
        <div role="row" className={cn(ROW_GRID, "sticky bottom-0 bg-slate-100")}>
          <span
            role="cell"
            className="col-span-2 text-sm font-medium text-slate-900 @4xl:col-span-3"
          >
            Registrar pagamento parcial
          </span>
          <div role="cell" className={WIDE_CELL}>
            <ClientCombobox
              clients={clientOptions}
              value={payingClientId}
              onChange={setPayingClientId}
              manage={manageClients}
              className="border-transparent"
            />
          </div>
          <div role="cell" className={WIDE_CELL}>
            <ClientPaymentPopover
              clientId={payingClientId}
              clientName={payingClient?.name}
              onRecorded={handleClientPaymentRecorded}
            />
          </div>
          <div role="cell" className={WIDE_CELL}>
            <ClientPaymentsHistoryPopover
              clientId={payingClientId}
              clientName={payingClient?.name}
              across={{ clientIds: selectedClientIds, agencyId, dateFrom, dateTo }}
              onUndone={handleClientPaymentUndoneFromHistory}
              onRefundUndone={() => {
                list.refresh()
                router.refresh()
              }}
            />
          </div>
        </div>
      </div>
    </div>
  )
}

// The amount to receive, editable in place. It is the total the client pays: the server keeps
// how far it is from the computed price, and the badge says so. An alteration-day row shows
// the alteration alone, so it is not where the total is typed - its issue-day row is.
// What goes back to the client when a ticket is cancelled: what the sale received less the
// fee kept. With no fee that is everything that came in.
function refundedOf(sale: Sale) {
  return Math.max(0, sale.received_cents - sale.cancellation_fee_cents)
}

function AmountCell({
  sale,
  cancelled,
  disabled,
  onCommit,
  onCountAsPaid,
  onRefunded,
  onDraftingChange,
}: {
  sale: Sale
  cancelled: boolean
  disabled: boolean
  onCommit: (amountCents: number) => void
  // Only offered on a cancelled sale with nothing received.
  onCountAsPaid: () => void
  // A refund lanced from this cancelled line's shortcut.
  onRefunded: (result: ClientRefundRecorded) => void
  // Told when typing starts and ends, so the list keeps this row mounted meanwhile.
  onDraftingChange: (drafting: boolean) => void
}) {
  const [draft, setDraftState] = useState<string | null>(null)
  function setDraft(next: string | null) {
    setDraftState(next)
    onDraftingChange(next !== null)
  }
  const shown = cancelled ? refundedOf(sale) : sale.amount_cents
  const adjusted = !cancelled && sale.price_adjustment_cents !== 0
  // A cancelled line can only give back what it received, so with nothing received there
  // is nothing to type.
  const editable =
    !disabled && !sale.alteration_day && (!cancelled || sale.received_cents > 0)
  const computed = sale.computed_amount_cents ?? sale.amount_cents - sale.price_adjustment_cents

  function commit() {
    if (draft === null) return
    const cents = parseCurrencyBRLInput(draft)
    setDraft(null)
    if (cents === null || cents < 0) {
      if (draft.trim() !== "") toast.error("Valor inválido.")
      return
    }
    onCommit(cents)
  }

  if (draft !== null) {
    return (
      <span role="cell" className="text-right @4xl:text-center">
        <input
          autoFocus
          inputMode="decimal"
          aria-label="Valor a receber"
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
          onBlur={commit}
          onKeyDown={(event) => {
            if (event.key === "Enter") event.currentTarget.blur()
            if (event.key === "Escape") setDraft(null)
          }}
          className="w-28 rounded-md border border-slate-300 px-2 py-1 text-right tabular-nums"
        />
      </span>
    )
  }

  return (
    <span
      role="cell"
      className="flex flex-col items-end gap-0.5 text-slate-900 tabular-nums @4xl:items-center"
    >
      {cancelled && sale.cancellation_fee_cents > 0 ? (
        <HoverCard openDelay={150} closeDelay={50}>
          <HoverCardTrigger asChild>
          <button
            type="button"
            disabled={!editable}
            onClick={() => setDraft((shown / 100).toFixed(2).replace(".", ","))}
            title={
              sale.alteration_day
                ? "O valor total se edita na linha do dia da emissão"
                : cancelled
                  ? "Valor devolvido ao cliente. Clique para mudar"
                  : "Clique para mudar o valor a receber"
            }
            className={cn(
              "rounded px-1 tabular-nums",
              editable && "cursor-text hover:bg-slate-200",
            )}
          >
            {formatCurrencyBRL(shown)}
          </button>
          </HoverCardTrigger>
          <HoverCardContent className="w-72 space-y-1 text-sm" align="center">
            <p className="font-medium text-slate-900">Devolvido ao cliente</p>
            <dl className="grid grid-cols-[1fr_auto] gap-x-3 gap-y-0.5 tabular-nums">
              <dt className="text-slate-500">Recebido</dt>
              <dd className="text-right">{formatCurrencyBRL(sale.received_cents)}</dd>
              <dt className="text-slate-500">Retido</dt>
              <dd className="text-right">− {formatCurrencyBRL(sale.cancellation_fee_cents)}</dd>
              <dt className="border-t pt-0.5 font-medium text-slate-900">Devolvido</dt>
              <dd className="border-t pt-0.5 text-right font-medium text-slate-900">
                {formatCurrencyBRL(shown)}
              </dd>
            </dl>
          </HoverCardContent>
        </HoverCard>
      ) : (
      <button
        type="button"
        disabled={!editable}
        onClick={() => setDraft((shown / 100).toFixed(2).replace(".", ","))}
        title={
          sale.alteration_day
            ? "O valor total se edita na linha do dia da emissão"
            : cancelled
              ? "Valor devolvido ao cliente. Clique para mudar"
              : "Clique para mudar o valor a receber"
        }
        className={cn(
          "rounded px-1 tabular-nums",
          editable && "cursor-text hover:bg-slate-200",
        )}
      >
        {formatCurrencyBRL(shown)}
      </button>
      )}
      {cancelled && sale.client_id && refundedOf(sale) > 0 && (
        <span className="flex flex-col items-end gap-0.5 @4xl:items-center">
          {sale.refunded_cents > 0 && (
            <span
              className="rounded-full bg-emerald-100 px-1.5 py-0.5 text-[10px] font-semibold tracking-wide text-emerald-900 uppercase"
              title={`${formatCurrencyBRL(sale.refunded_cents)} desse valor já voltou para o cliente`}
            >
              devolvido {formatCurrencyBRL(sale.refunded_cents)}
            </span>
          )}
          {sale.refunded_cents < refundedOf(sale) && (
            <ClientRefundPopover
              clientId={sale.client_id}
              clientName={sale.client_name ?? undefined}
              defaultAmountCents={refundedOf(sale) - sale.refunded_cents}
              saleId={sale.id}
              onRecorded={onRefunded}
            >
              <button
                type="button"
                disabled={disabled}
                title="O dinheiro já voltou para o cliente? Tira do crédito dele e marca esta linha como devolvida"
                className="text-[11px] text-sky-700 underline-offset-2 hover:underline disabled:opacity-50"
              >
                {sale.refunded_cents > 0 ? "Devolver o resto" : "Marcar como devolvido"}
              </button>
            </ClientRefundPopover>
          )}
        </span>
      )}
      {cancelled && sale.received_cents === 0 && (
        <span className="flex flex-col items-end gap-0.5 @4xl:items-center">
          <span
            className="rounded-full bg-amber-100 px-1.5 py-0.5 text-[10px] font-semibold tracking-wide text-amber-900 uppercase"
            title="Nenhum pagamento registrado nesta emissão"
          >
            não paga
          </span>
          <button
            type="button"
            disabled={disabled}
            onClick={onCountAsPaid}
            title="Se o cliente já tinha pago e não constava, registra o valor total como pago: o valor volta como crédito, menos o que ficou retido"
            className="text-[11px] text-sky-700 underline-offset-2 hover:underline disabled:opacity-50"
          >
            Já estava paga? Considerar paga
          </button>
        </span>
      )}
      {adjusted && (
        <span
          className="rounded-full bg-sky-100 px-1.5 py-0.5 text-[10px] font-semibold tracking-wide text-sky-900 uppercase"
          title={`Calculado ${formatCurrencyBRL(computed)} (${sale.price_adjustment_cents > 0 ? "+" : "−"}${formatCurrencyBRL(Math.abs(sale.price_adjustment_cents))})`}
        >
          ajustado
        </span>
      )}
    </span>
  )
}

// A row still on its way from the server, drawn in the shape of a real one - the date, the
// locator, the amount and the three controls - so it reads as loading rather than as an
// empty line. Every cell fits the row's height, which has to match the estimate exactly.
function SkeletonRow() {
  const bar = "rounded bg-slate-200"
  const control = "h-8 w-full rounded-md bg-slate-100"
  return (
    <>
      <span className="flex items-center">
        <span className={cn(bar, "h-3 w-20")} />
      </span>
      <span className="flex items-center">
        <span className={cn(bar, "h-3.5 w-16")} />
      </span>
      <span className="flex items-center justify-end @4xl:justify-center">
        <span className={cn(bar, "h-3.5 w-20")} />
      </span>
      <span className={cn(WIDE_CELL, "hidden @4xl:block")}>
        <span className={cn(control, "block")} />
      </span>
      <span className={cn(WIDE_CELL, "hidden @4xl:block")}>
        <span className={cn(control, "block bg-slate-200")} />
      </span>
      <span className={cn(WIDE_CELL, "hidden @4xl:block")}>
        <span className={cn(control, "block")} />
      </span>
    </>
  )
}

// A few skeleton rows at an edge of the stretch, while the next page is on its way.
function LoadingRows({ count = 3 }: { count?: number }) {
  return (
    <div aria-label="Carregando vendas" role="status">
      {Array.from({ length: count }, (_, key) => (
        <div
          key={key}
          style={{ height: ESTIMATED_ROW_PX }}
          className={cn(ROW_GRID, "animate-pulse overflow-hidden border-b")}
        >
          <SkeletonRow />
        </div>
      ))}
    </div>
  )
}

// The table as it stands before its first page: the narrow layout's filter buttons, the
// header row and the loading rows, in the table's own grid. The route's loading.tsx renders
// it, and the table draws the same rows until the sales arrive, so nothing moves in between.
export function SalesClientsTableSkeleton() {
  return (
    <div className="@container flex flex-col gap-3">
      <div className="flex gap-2 @4xl:hidden">
        <Skeleton className="h-8 w-24" />
        <Skeleton className="h-8 w-24" />
      </div>
      <div className="max-h-[calc(100vh-17rem)] min-h-64 overflow-hidden rounded-lg border bg-white">
        <div
          className={cn(
            ROW_GRID,
            "hidden border-b bg-slate-100 text-sm font-medium text-slate-900 @4xl:grid",
          )}
        >
          <span>Data</span>
          <span>Emissão</span>
          <span className="text-center">Valor</span>
          {/* The column filters' icons hold the header at the height it has once loaded. */}
          <span className="flex items-center justify-center gap-1.5">
            Cliente
            <span className="inline-flex h-5 w-5 items-center justify-center text-slate-300">
              <ListFilter className="h-3.5 w-3.5" />
            </span>
          </span>
          <span className="flex items-center justify-center gap-1.5">
            Situação
            <span className="inline-flex h-5 w-5 items-center justify-center text-slate-300">
              <ListFilter className="h-3.5 w-3.5" />
            </span>
          </span>
          <span className="text-center">Observação</span>
        </div>
        <LoadingRows count={INITIAL_LOADING_ROWS} />
      </div>
    </div>
  )
}
