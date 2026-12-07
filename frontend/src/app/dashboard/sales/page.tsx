import type { Metadata } from "next"
import { Suspense } from "react"
import { cookies } from "next/headers"
import { FileText, TriangleAlert } from "lucide-react"
import { env } from "@/lib/env"
import { fetchList } from "@/lib/fetch-list"
import { canAccess } from "@/lib/navigation"
import { getSessionUser } from "@/lib/session"
import { readStickyFilters, stickySearchParams } from "@/lib/sticky-filters"
import { Button } from "@/components/ui/button"
import { getClientBalancesSchema, getClientPaymentsSchema } from "@/schemas/sale"
import { getClientsSchema, type Client } from "@/schemas/client"
import { getAgenciesSchema, type Agency } from "@/schemas/agency"
import { SalesViewToggle } from "@/components/sales/sales-view-toggle"
import { SalesFilterBar } from "@/components/sales/sales-filter-bar"
import { SalesPeriodFilter } from "@/components/sales/sales-period-filter"
import { SalesClientsTable } from "@/components/sales/sales-clients-table"
import { SalesHelpPopover } from "@/components/sales/sales-help-popover"
import { ClientReportButton } from "@/components/sales/client-report-button"
import { LiveRefresh } from "@/components/layout/live-refresh"
import { ListSearchBar } from "@/components/shared/list-search-bar"
import {
  buildSalesQuery,
  resolveSalesFilters,
  resolveSalesClientsPeriod,
  SALES_URL_KEYS,
  singleClientId,
  type SalesSearchParams,
} from "./period-params"
import { defaultAgencyId } from "@/lib/default-agency"

export const metadata: Metadata = {
  title: "Controle de pagamentos",
  description:
    "Quanto cada cliente comprou no período e quanto ainda deve à agência.",
}

export default async function SalesClientsPage({
  searchParams,
}: {
  searchParams: Promise<SalesSearchParams>
}) {
  const cookieStore = await cookies()
  const token = cookieStore.get("auth_token")?.value
  const authHeader = { Authorization: `Bearer ${token}` }
  const api = `${env.BACKEND_URL}/api/v1`

  // A bare URL (every sidebar link is one) falls back to the filters this browser
  // session last used here, so the screen is already filtered on the first paint.
  const params = stickySearchParams(
    await searchParams,
    readStickyFilters(cookieStore, "/dashboard/sales"),
    SALES_URL_KEYS,
  )
  const period = resolveSalesClientsPeriod(params)
  // This view only offers agency, client and payment status. Program, account and issuer
  // are dropped even when the URL or the remembered cookie still carries them (the screen
  // used to have those filters): applied with no control on screen, they would hide sales
  // with nothing saying why.
  const filters = {
    ...resolveSalesFilters(params),
    loyalty_program_id: "",
    account_id: "",
    issuer_id: "",
  }
  const query = buildSalesQuery(period, filters)

  // One client filtered: the table closes with what that client owes, and their credit is
  // part of the answer - money already handed over that no sale has taken yet.
  const filteredClientId = singleClientId(filters.client_ids)

  // The sales themselves are not fetched here: the table asks for the window on screen as
  // it scrolls (GET /sales/page), which is what lets "every issuance" be the default.
  const [user, clients, agencies, clientCreditCents, clientBalances] = await Promise.all([
    getSessionUser(),
    fetchList<Client>(`${api}/clients`, getClientsSchema.response, authHeader),
    fetchList<Agency>(
      `${api}/agencies`,
      getAgenciesSchema.response,
      authHeader,
    ),
    filteredClientId ? fetchClientCredit(api, filteredClientId, authHeader) : null,
    fetchClientOwedCents(api, filters.agency_id, authHeader),
  ])

  const viewerIsDev = user?.role === "dev"
  const pendingAgencyCount = viewerIsDev
    ? (clients ?? []).filter((c) => c.agency_id === null).length
    : 0

  // The backend falls back to the user's default agency when agency_id is absent; resolving
  // it here too is what lets the combobox show its name instead of an empty placeholder.
  const effectiveFilters = {
    ...filters,
    agency_id: filters.agency_id || defaultAgencyId(agencies) || "",
  }

  return (
    <div className="p-4 sm:p-8">
      {/* The table refreshes its own rows and totals on every event; the route is only
          refetched for what it alone renders that events move - the filtered client's
          credit. Refreshing it always re-read the whole client register, the agencies and
          the session on every colleague's issuance, against a per-user rate limit. */}
      {filteredClientId && <LiveRefresh />}
      <div className="flex flex-col gap-4 sm:gap-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h1 className="text-lg font-semibold text-slate-800">
            Controle de pagamentos
          </h1>
          <div className="flex flex-wrap items-center gap-2">
            <Button asChild variant="outline">
              {/* Native download: the backend sets the filename via Content-Disposition, and
                  `query` is the same string that fetched the list on screen. */}
              <a href={`/api/sales/export?${query.toString()}`} download>
                <FileText className="h-4 w-4" />
                Exportar
              </a>
            </Button>
            <ClientReportButton query={query.toString()} />
            <SalesHelpPopover />
          </div>
        </div>

        {/* The to-do list for making clients.agency_id NOT NULL: the clients migration 000072
            could not place, because they bought through more than one agency. Only a dev is
            handed them, and the pencil in "Vincular cliente..." is where one is assigned. */}
        {pendingAgencyCount > 0 && (
          <div className="flex items-center gap-2 rounded-md border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900">
            <TriangleAlert className="h-4 w-4 shrink-0" />
            {pendingAgencyCount === 1
              ? "1 cliente ainda está sem agência"
              : `${pendingAgencyCount} clientes ainda estão sem agência`}
            . Eles aparecem em &quot;Vincular cliente...&quot; marcados &quot;Sem agência&quot;: o
            lápis ao lado do nome escolhe a agência.
          </div>
        )}

        <SalesViewToggle
          active="clients"
          canSeeSuppliers={canAccess(user?.role, ["admin"])}
        />

        <SalesFilterBar
          variant="clients"
          agencies={agencies ?? []}
          loyaltyPrograms={[]}
          accounts={[]}
          people={[]}
          initialFilters={effectiveFilters}
        >
          <SalesPeriodFilter
            dateFrom={period.date_from}
            dateTo={period.date_to}
            all={period.all}
          />
          <div className="w-full sm:w-72">
            <Suspense fallback={<div className="h-14" />}>
              {/* Same box and minimum as the issuances screen: three characters is an IATA
                  code, and fewer would match most of the history. */}
              <ListSearchBar
                placeholder="PNR, passageiro, origem ou destino"
                minLength={3}
              />
            </Suspense>
          </div>
        </SalesFilterBar>

        <SalesClientsTable
          query={query.toString()}
          // A sale's client belongs to the sale's agency, so the pickers offer only the
          // clients of the agency this list is showing.
          // A dev also gets the clients that have no agency yet (migration 72): the client
          // form in the picker is where one is assigned.
          clients={(clients ?? []).filter(
            (c) =>
              c.agency_id === effectiveFilters.agency_id ||
              (viewerIsDev && c.agency_id === null),
          )}
          agencyId={effectiveFilters.agency_id}
          clientFilter={filters.client_ids}
          clientCreditCents={clientCreditCents}
          clientOwedCents={clientBalances}
          dateFrom={period.date_from}
          dateTo={period.date_to}
          paidFilter={filters.paid}
          agencies={agencies ?? []}
          viewerIsDev={viewerIsDev}
        />
      </div>
    </div>
  )
}

// What each client owes, by client id, for the debt dots in the client filter. Null when it
// could not be read - the filter then draws no dots rather than green ones nobody checked.
async function fetchClientOwedCents(
  api: string,
  agencyId: string,
  authHeader: Record<string, string>,
): Promise<Record<string, number> | null> {
  const balances = await fetchList<{ client_id: string; owed_cents: number }>(
    `${api}/sales/clients/balances${agencyId ? `?agency_id=${encodeURIComponent(agencyId)}` : ""}`,
    getClientBalancesSchema.response,
    authHeader,
  )
  if (!balances) return null
  return Object.fromEntries(balances.map((b) => [b.client_id, b.owed_cents]))
}

// The client's credit, or null when it could not be read - the total row then shows the
// debt alone rather than a credit of zero that nobody checked.
async function fetchClientCredit(
  api: string,
  clientId: string,
  authHeader: Record<string, string>,
): Promise<number | null> {
  try {
    const res = await fetch(
      `${api}/sales/client-payments?client_id=${encodeURIComponent(clientId)}`,
      { headers: authHeader, cache: "no-store" },
    )
    const parsed = getClientPaymentsSchema.response.safeParse(await res.json())
    if (!res.ok || !parsed.success) return null
    return parsed.data.data?.credit_cents ?? null
  } catch {
    return null
  }
}
