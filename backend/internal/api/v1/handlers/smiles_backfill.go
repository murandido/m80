package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/murandido/m-80-backend/carriers/smiles"
	"github.com/murandido/m-80-backend/internal/api/v1/schemas"
	"github.com/murandido/m-80-backend/internal/businessday"
	"github.com/murandido/m-80-backend/internal/smilessync"
	"github.com/murandido/m-80-backend/internal/utils"
)

// smilesBackfillTimeout bounds a manual read: a renewal, two balance reads and the statement.
const smilesBackfillTimeout = 2 * time.Minute

// BackfillSmilesStatement handles POST /accounts/{id}/smiles-statement/backfill
//
// @Summary      Reler o extrato da Smiles desde uma data
// @Description  Lê o extrato da conta desde o dia informado até hoje, mesmo que o saldo não tenha mudado, e substitui as linhas gravadas nesse período. Recusa gravar se a Smiles devolver menos linhas do que já há no período. Nenhum lote é criado.
// @Tags         Estoque de pontos
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id       path  string                         true  "Conta"
// @Param        request  body  schemas.SmilesBackfillRequest  true  "Primeiro dia a ler"
// @Success      200  {object}  schemas.SmilesBackfillSingleResponse
// @Failure      400  {object}  schemas.ErrorResponse "Data inválida"
// @Failure      401  {object}  schemas.ErrorResponse "Não autenticado"
// @Failure      403  {object}  schemas.ErrorResponse "Requer dev"
// @Failure      404  {object}  schemas.ErrorResponse "Conta não encontrada"
// @Failure      409  {object}  schemas.ErrorResponse "Saldo mudou durante a leitura, ou extrato menor que o gravado"
// @Failure      422  {object}  schemas.ErrorResponse "Conta sem sessão ou sem acompanhar extrato"
// @Failure      429  {object}  schemas.ErrorResponse "A Smiles está limitando as tentativas"
// @Failure      503  {object}  schemas.ErrorResponse "A Smiles não respondeu"
// @Router       /accounts/{id}/smiles-statement/backfill [post]
func (h *SmilesConnectHandler) BackfillSmilesStatement(w http.ResponseWriter, r *http.Request) {
	account, ok := h.account(w, r)
	if !ok {
		return
	}

	var body schemas.SmilesBackfillRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		utils.SendError(w, r, http.StatusBadRequest, "Pedido inválido")
		return
	}
	from, err := time.Parse(time.DateOnly, body.From)
	now := time.Now()
	if err != nil || from.Format(time.DateOnly) > now.In(businessday.Location).Format(time.DateOnly) {
		utils.SendError(w, r, http.StatusBadRequest, "Informe uma data inicial válida, até hoje")
		return
	}

	// Detached from the request: the round rotates the stored session, and a closed tab
	// cancelling it midway could spend the old token without keeping the new one.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), smilesBackfillTimeout)
	defer cancel()

	lines, err := smilessync.Backfill(ctx, h.DB, h.Client, h.Guard, account, from, now)
	if err != nil {
		slog.Warn("smiles backfill: did not complete", "account_id", account.ID, "err", err)
		switch {
		case errors.Is(err, smilessync.ErrStatementNotTracked):
			utils.SendError(w, r, http.StatusUnprocessableEntity,
				"Esta conta não acompanha extrato. Ligue \"Acompanhar extrato\" no cadastro dela.")
		case errors.Is(err, smilessync.ErrNotConnected), errors.Is(err, smiles.ErrSessionExpired):
			utils.SendError(w, r, http.StatusUnprocessableEntity,
				"A conta está sem sessão da Smiles. Conecte de novo antes de reler o extrato.")
		case errors.Is(err, smilessync.ErrBalanceMoved):
			utils.SendError(w, r, http.StatusConflict,
				"O saldo mudou durante a leitura e nada foi gravado. Tente de novo.")
		case errors.Is(err, smilessync.ErrShortStatement):
			utils.SendError(w, r, http.StatusConflict,
				"A Smiles devolveu menos linhas do que já temos nesse período. Nada foi gravado.")
		default:
			h.sendClientError(w, r, err, "Não consegui reler o extrato")
		}
		return
	}

	slog.Info("smiles backfill: done", "account_id", account.ID, "from", body.From, "lines", lines)
	utils.SendJSON(w, r, http.StatusOK, "Extrato relido", schemas.SmilesBackfillResponse{Lines: lines})
}
