package handlers

import (
	"net/http"
	"sort"

	"github.com/murandido/m-80-backend/internal/api/v1/schemas"
	"github.com/murandido/m-80-backend/internal/utils"
)

// GetClientBalances handles the GET /sales/clients/balances route.
//
// @Summary      Saldo devedor de cada cliente
// @Description  Soma, por cliente da agência, o saldo de todas as vendas, sem filtro de período: quem deve continua devendo fora do mês exibido. É a mesma conta do "Total devido" da Visão Clientes.
// @Tags         sales
// @Produce      json
// @Security     BearerAuth
// @Param        agency_id  query  string  false  "UUID da agência (padrão: a agência principal)"
// @Success      200  {object}  schemas.ClientBalanceListResponse
// @Failure      401  {object}  schemas.ErrorResponse "Não autenticado"
// @Failure      500  {object}  schemas.ErrorResponse "Erro ao buscar vendas"
// @Router       /sales/clients/balances [get]
func (h *SaleHandler) GetClientBalances(w http.ResponseWriter, r *http.Request) {
	agencyID, err := resolveAgencyFilter(h.DB, r)
	if err != nil {
		sendAgencyFilterError(w, r, err)
		return
	}

	var rows []saleRow
	if err := saleListQuery(h.DB.WithContext(r.Context())).
		Where("issuances.agency_id = ? AND sales.client_id IS NOT NULL", agencyID).
		Scan(&rows).Error; err != nil {
		utils.SendError(w, r, http.StatusInternalServerError, "Failed to fetch sales")
		return
	}

	// toSaleResponse is the one place that knows a sale's balance (adjustments, fee on a
	// cancelled sale), so this total can never drift from the page's "Total devido".
	owedByClient := map[string]int{}
	for _, row := range rows {
		owedByClient[*row.ClientID] += toSaleResponse(row).BalanceCents
	}

	balances := make([]schemas.ClientBalanceResponse, 0, len(owedByClient))
	for clientID, owed := range owedByClient {
		balances = append(balances, schemas.ClientBalanceResponse{ClientID: clientID, OwedCents: owed})
	}
	sort.Slice(balances, func(i, j int) bool { return balances[i].ClientID < balances[j].ClientID })

	utils.SendJSON(w, r, http.StatusOK, "Client balances fetched successfully", balances)
}
