package routes

import (
	"net/http"
	"testing"

	"github.com/murandido/m-80-backend/internal/data"
)

// A backfill rewrites months of stored history, so an admin is not enough.
func TestRegisterSmilesStatementRoutes_BackfillRequiresDev(t *testing.T) {
	const path = "/accounts/00000000-0000-0000-0000-000000000001/smiles-statement/backfill"
	if code := callRoute(t, registerSmilesRoutes, data.RoleAdmin, http.MethodPost, path); code != http.StatusForbidden {
		t.Fatalf("status for an admin: got %d, want %d", code, http.StatusForbidden)
	}
}
