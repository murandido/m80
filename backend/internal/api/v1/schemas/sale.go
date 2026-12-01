package schemas

import "time"

// UpdateSaleRequest is the payload for PATCH /sales/{id}. Both fields are optional
// pointers: nil means "don't change this field". An explicit null client_id unlinks the
// sale from its client, which is why the handler has to look at the raw body to tell
// "absent" from "null".
type UpdateSaleRequest struct {
	ClientID *string `json:"client_id" validate:"omitempty,uuid"`
	// Paid is the one-click switch. It is translated into the statement: true records a
	// payment for whatever is missing, false clears the statement. Partial amounts go
	// through /sales/{id}/payments or, for a lump sum over several sales,
	// /sales/client-payments.
	Paid *bool `json:"paid" validate:"omitempty"`
	// Note follows client_id's rules: absent leaves it alone, and an explicit null - or an
	// empty string - clears it.
	Note *string `json:"note" validate:"omitempty,max=1000"`
	// AmountCents sets what the client pays for the sale, in centavos: the total, not the
	// difference. The server keeps the difference from the computed price, so sending the
	// computed price back clears it. Refused on a cancelled sale, whose amount is its fee.
	AmountCents *int `json:"amount_cents" validate:"omitempty,min=0"`
}

// CreateSalePaymentRequest is the payload for POST /sales/{id}/payments.
type CreateSalePaymentRequest struct {
	// AmountCents is in centavos and may be negative - that is how money handed back to
	// the client is recorded. Zero is refused: a movement of nothing is only ever a typo.
	AmountCents int `json:"amount_cents" validate:"required" example:"40000"`
	// PaidOn (YYYY-MM-DD) is the day the money moved, which is what the operator knows.
	PaidOn string  `json:"paid_on" validate:"required,datetime=2006-01-02" example:"2026-08-14"`
	Note   *string `json:"note" validate:"omitempty"`
}

// CreateClientPaymentRequest is the payload for POST /sales/client-payments: a lump sum
// received from a client, spread over their open sales oldest first.
type CreateClientPaymentRequest struct {
	ClientID string `json:"client_id" validate:"required,uuid"`
	// AmountCents is in centavos and must be positive: money handed back is recorded on
	// the sale it belongs to, not spread over a client.
	AmountCents int `json:"amount_cents" validate:"required,gt=0" example:"120000"`
	// PaidOn (YYYY-MM-DD) is the day the money moved.
	PaidOn string `json:"paid_on" validate:"required,datetime=2006-01-02" example:"2026-09-14"`
}

// ClientPaymentResponse says what a lump sum did.
type ClientPaymentResponse struct {
	// ClientPaymentID is the payment just recorded - what the panel's undo deletes.
	ClientPaymentID string `json:"client_payment_id"`
	// SaleIDs are the sales whose lines changed.
	SaleIDs []string `json:"sale_ids"`
	// AppliedCents is how much of the amount went into sales; the rest became credit.
	AppliedCents int `json:"applied_cents" example:"100000"`
	// SettledSales counts the sales left with nothing to pay.
	SettledSales int `json:"settled_sales" example:"2"`
	// CreditCents is the client's credit after the payment, kept for their next sales.
	CreditCents int `json:"credit_cents" example:"20000"`
}

// ClientPaymentSingleResponse is the envelope returned by POST /sales/client-payments.
type ClientPaymentSingleResponse struct {
	Success bool                  `json:"success"`
	Message string                `json:"message"`
	Data    ClientPaymentResponse `json:"data"`
}

// ClientPaymentHistoryResponse is a client's payments, undone ones included, and the
// credit they leave - what GET /sales/client-payments returns. Asked for several clients
// at once, it is their payments in the period and the credit they hold between them.
type ClientPaymentHistoryResponse struct {
	// CreditCents is what the active payments brought in and no sale took.
	CreditCents int                        `json:"credit_cents" example:"20000"`
	Payments    []ClientPaymentHistoryItem `json:"payments"`
	// Refunds is the money handed back out of that credit, listed beside the payments.
	Refunds []ClientRefundHistoryItem `json:"refunds"`
}

// ClientPaymentHistoryItem is one lump sum and where its money is now.
type ClientPaymentHistoryItem struct {
	ID string `json:"id"`
	// ClientID and ClientName say whose payment it is, which the history of several
	// clients at once has to show on every line.
	ClientID      string    `json:"client_id"`
	ClientName    string    `json:"client_name"`
	AmountCents   int       `json:"amount_cents" example:"120000"`
	PaidOn        string    `json:"paid_on" example:"2026-09-14"`
	CreatedByName string    `json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
	// DeletedAt is set on an undone payment, which keeps no allocations.
	DeletedAt     *time.Time `json:"deleted_at"`
	DeletedByName *string    `json:"deleted_by_name"`
	// Allocations are the sales this payment covers, oldest first. What they do not add
	// up to is part of the credit.
	Allocations []ClientPaymentAllocation `json:"allocations"`
}

// ClientPaymentAllocation is the part of a lump sum that sits on one sale.
type ClientPaymentAllocation struct {
	SaleID         string `json:"sale_id"`
	ProgramLocator string `json:"program_locator" example:"ABC123"`
	AmountCents    int    `json:"amount_cents" example:"50000"`
}

// CreateClientRefundRequest is the payload for POST /sales/client-refunds: money handed
// back to a client out of their credit.
type CreateClientRefundRequest struct {
	ClientID string `json:"client_id" validate:"required,uuid"`
	// AmountCents is in centavos, positive, and cannot be more than the client's credit.
	AmountCents int `json:"amount_cents" validate:"required,gt=0" example:"80000"`
	// PaidOn (YYYY-MM-DD) is the day the money went back.
	PaidOn string  `json:"paid_on" validate:"required,datetime=2006-01-02" example:"2026-12-01"`
	Note   *string `json:"note" validate:"omitempty"`
	// SaleID is the cancelled line the money came from, when it came from one. Only
	// informational: it makes the line read "devolvido" and moves no balance.
	SaleID *string `json:"sale_id" validate:"omitempty,uuid"`
}

// ClientRefundResponse says what a refund left of the client's credit.
type ClientRefundResponse struct {
	ClientRefundID string `json:"client_refund_id"`
	// CreditCents is the client's credit after the refund.
	CreditCents int `json:"credit_cents" example:"30000"`
}

// ClientRefundSingleResponse is the envelope returned by POST /sales/client-refunds.
type ClientRefundSingleResponse struct {
	Success bool                 `json:"success"`
	Message string               `json:"message"`
	Data    ClientRefundResponse `json:"data"`
}

// ClientRefundUndoResponse says what the credit is after a refund was taken back.
type ClientRefundUndoResponse struct {
	CreditCents int `json:"credit_cents" example:"110000"`
}

// ClientRefundUndoSingleResponse is the envelope returned by DELETE /sales/client-refunds/{id}.
type ClientRefundUndoSingleResponse struct {
	Success bool                     `json:"success"`
	Message string                   `json:"message"`
	Data    ClientRefundUndoResponse `json:"data"`
}

// ClientRefundHistoryItem is one refund in the client's history, undone ones included.
type ClientRefundHistoryItem struct {
	ID         string `json:"id"`
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	// SaleID and ProgramLocator name the cancelled line it came from, when it came from one.
	SaleID         *string    `json:"sale_id"`
	ProgramLocator *string    `json:"program_locator"`
	AmountCents    int        `json:"amount_cents" example:"80000"`
	PaidOn         string     `json:"paid_on" example:"2026-12-01"`
	Note           *string    `json:"note"`
	CreatedByName  string     `json:"created_by_name"`
	CreatedAt      time.Time  `json:"created_at"`
	DeletedAt      *time.Time `json:"deleted_at"`
	DeletedByName  *string    `json:"deleted_by_name"`
}

// ClientPaymentUndoResponse says what undoing a payment moved.
type ClientPaymentUndoResponse struct {
	SaleIDs     []string `json:"sale_ids"`
	CreditCents int      `json:"credit_cents" example:"0"`
}

// SalePaymentResponse is one line of a sale's statement.
type SalePaymentResponse struct {
	ID          string `json:"id"`
	SaleID      string `json:"sale_id"`
	AmountCents int    `json:"amount_cents" example:"40000"`
	// PaidOn is a calendar day (YYYY-MM-DD), not an instant: the operator knows the day
	// the money moved, not the hour. CreatedAt is when the line was typed.
	PaidOn        string    `json:"paid_on" example:"2026-08-14"`
	Note          *string   `json:"note"`
	CreatedByID   string    `json:"created_by_id"`
	CreatedByName string    `json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
}

// SaleResponse is a flat, denormalized view of a sale for the "Vendas > Clientes" table -
// no nested relations. Monetary fields are in cents, like everywhere else in the API.
type SaleResponse struct {
	ID         string  `json:"id"`
	IssuanceID string  `json:"issuance_id"`
	ClientID   *string `json:"client_id"`
	ClientName *string `json:"client_name"`
	Paid       bool    `json:"paid"`
	Note       *string `json:"note"`
	// ClientPaymentCents is the part of PaidCents that came from the client's lump-sum
	// payments. Such a sale cannot be switched back to unpaid; the payment is undone in
	// the client's history instead. ClientPaymentPaidOn (YYYY-MM-DD) is the latest of them.
	ClientPaymentCents  int     `json:"client_payment_cents"`
	ClientPaymentPaidOn *string `json:"client_payment_paid_on"`

	ProgramLocator    string    `json:"program_locator"`
	MainPassengerName *string   `json:"main_passenger_name"`
	IssuedAt          time.Time `json:"issued_at"`
	IssuerName        string    `json:"issuer_name"`

	Points             int  `json:"points"`
	ValueOfTheThousand int  `json:"value_of_the_thousand"`
	Taxes              *int `json:"taxes"`
	// AmountCents is what the client owes: points/1000 * value_of_the_thousand + taxes.
	AmountCents int `json:"amount_cents"`
	// PaidCents is the sum of the sale's payments, which can exceed AmountCents (the
	// client overpaid) or go negative (more was handed back than came in).
	PaidCents int `json:"paid_cents"`
	// ReceivedCents is the money that reached the sale. On a cancelled sale it also holds
	// what the sale had when it was cancelled, which the replay of the client's lump sums
	// takes off PaidCents. What goes back to the client is ReceivedCents less the fee.
	ReceivedCents int `json:"received_cents"`
	// RefundedCents is what was handed back to the client from this cancelled line
	// (client_refunds pointing at it, undone ones left out). Zero on a live sale.
	RefundedCents int `json:"refunded_cents"`
	// BalanceCents is what is still missing: AmountCents - PaidCents. Zero or less means
	// settled, which is exactly what Paid reports.
	BalanceCents int `json:"balance_cents"`

	AccountID           string `json:"account_id"`
	AccountLabel        string `json:"account_label"`
	LoyaltyProgramName  string `json:"loyalty_program_name"`
	LoyaltyProgramColor string `json:"loyalty_program_color"`

	// CancellationFeeCents is the airline's cancellation fee on a cancelled sale, which the
	// client pays: it is what BalanceCents still counts against what was paid. Zero on a
	// live sale.
	CancellationFeeCents int `json:"cancellation_fee_cents"`
	// PriceAdjustmentCents is what the payments control set above (positive) or below
	// (negative) the computed price; AmountCents already includes it. ComputedAmountCents is
	// the price without it, so the screen can say what the sale would have been.
	PriceAdjustmentCents int `json:"price_adjustment_cents"`
	ComputedAmountCents  int `json:"computed_amount_cents"`
	// AdjustmentCents is what the ticket's alterations add to the price, zero when it was
	// never altered. The panel badges an altered sale with it.
	AdjustmentCents int `json:"adjustment_cents"`
	// AlterationDay says the sale is listed because its ticket was altered in the period,
	// not because it was issued there. On such a row, when everything before the alteration
	// was already paid, AmountCents and PaidCents describe the alteration alone - what there
	// is to collect that day. When it was not paid, they stay the whole sale.
	AlterationDay bool `json:"alteration_day"`

	// CancelledAt set means the sale was reopened by the issuance being cancelled: money
	// already collected has to go back, as opposed to simply never having been charged.
	// There is no "deleted" counterpart - deleting an issuance deletes its sale.
	CancelledAt *time.Time `json:"cancelled_at"`
}

// UpdateSupplierIssuancesRequest sets the payment terms on a set of issuances: what the
// agency pays per thousand miles, and whether the taxes are reimbursed on top.
//
// It takes an explicit list of ids rather than the filters that produced them: re-deriving
// the set on the server would let it write to rows the operator never saw, and the whole
// point of the confirmation dialog is that the two are the same set.
//
// Both terms are optional and an omitted one is left alone, which is what lets one endpoint
// serve four controls - the cell, the bulk rate, the row's tax tick and the bulk tax
// buttons - without four code paths that can drift apart. Note that omitted is not the same
// as null for the rate: see UpdateSupplierIssuances for how the two are told apart.
type UpdateSupplierIssuancesRequest struct {
	// IssuanceIDs is required and must not be empty - an UPDATE with no WHERE is not a
	// reachable state through this endpoint.
	IssuanceIDs []string `json:"issuance_ids" validate:"required,min=1,max=1000,dive,uuid"`
	// CostOfTheThousand is in centavos. Null clears the rate back to "not agreed yet",
	// which is what makes the payment summary refuse to generate again.
	CostOfTheThousand *int `json:"cost_of_the_thousand" validate:"omitempty,min=0" example:"1650"`
	// TaxesIncludedInCost says whether the taxes are reimbursed on these issuances.
	TaxesIncludedInCost *bool `json:"taxes_included_in_cost" example:"true"`
	// Reviewed marks these issuances as already checked while reconciling. Unlike the two
	// terms above it changes no money - it records who has already looked.
	Reviewed *bool `json:"reviewed" example:"true"`
	// CancelledCPFFee is what the supplier charges, in centavos, for the CPFs a cancelled
	// booking burned. Only accepted on cancelled issuances; null clears it.
	CancelledCPFFee *int `json:"cancelled_cpf_fee" validate:"omitempty,min=0" example:"12000"`
}

// UpdateSupplierIssuancesResponse reports how many issuances the write actually touched,
// which the panel compares against what it asked for.
type UpdateSupplierIssuancesResponse struct {
	Updated int `json:"updated" example:"47"`
}

// SupplierIssuanceResponse is one line of an account's statement - the un-aggregated
// version of the balance above.
//
// An issuance produces an "issued" line in the period it was created and, separately, a
// "refund" line in the period it was cancelled: miles that were paid for and came back are
// money owed in the other direction, in the month the cancellation happened rather than the
// month of the original booking. An issuance created and cancelled inside the same period
// therefore produces both lines, and they cancel out.
//
// Points and Taxes arrive already signed - negative on a refund - so a caller only ever has
// to sum. There is no amount in reais here on purpose: whether taxes count towards what is
// paid is a choice made on screen, so the money is computed by whoever is displaying it,
// from CostOfTheThousand.
type SupplierIssuanceResponse struct {
	IssuanceID string `json:"issuance_id"`
	// AccountID and AccountLabel say which account the line came out of. Redundant when the
	// view is grouped by account and the point of the line when it is grouped by
	// administrator, where one row mixes several accounts.
	AccountID    string `json:"account_id"`
	AccountLabel string `json:"account_label"`
	// Kind is "issued" or "refund".
	Kind string `json:"kind" example:"issued"`
	// AdjustmentID is set on a line that is an alteration to the ticket rather than the
	// booking or its cancellation. Such a line is still "issued" (miles charged) or
	// "refund" (miles given back), so a panel that does not know alterations reads it right.
	AdjustmentID     *string `json:"adjustment_id,omitempty"`
	AdjustmentReason *string `json:"adjustment_reason,omitempty"`
	// Date is the issuance's created_at, or its cancelled_at on a refund line.
	Date                time.Time `json:"date"`
	ProgramLocator      string    `json:"program_locator" example:"ABC123"`
	AirlineLocator      *string   `json:"airline_locator"`
	OriginIATACode      *string   `json:"origin_iata_code" example:"GRU"`
	DestinationIATACode *string   `json:"destination_iata_code" example:"MIA"`

	Points int  `json:"points" example:"50000"`
	Taxes  *int `json:"taxes" example:"8400"`
	// CostOfTheThousand is what the agency pays the administrator per thousand miles, in
	// centavos. Nil means it has not been agreed yet, which is what makes the payment
	// summary refuse to generate rather than under-report the debt.
	CostOfTheThousand *int `json:"cost_of_the_thousand" example:"1650"`
	// CostCents is the exact amount the points inventory charged this line, present only
	// on an account that owns its points. It is the sum of the batch slices that paid for
	// the booking, and the figure the total is built from - CostOfTheThousand beside it is
	// that same amount rounded to a whole centavo per thousand, for display.
	CostCents *int `json:"cost_cents" example:"504245"`
	// CostFromInventory tells the screen this line's cost came from the batches and must
	// not be offered for editing. An inventory booking the FIFO has not covered yet is
	// false here, and its rate is typed like any other.
	CostFromInventory bool `json:"cost_from_inventory" example:"false"`
	// OwnsPointInventory says the line belongs to an account whose points we bought. Kept
	// for the panels still running the bundle that locked the field on this alone.
	OwnsPointInventory bool `json:"owns_point_inventory" example:"false"`
	// TaxesIncludedInCost says whether Taxes is part of what is paid for this line.
	TaxesIncludedInCost bool `json:"taxes_included_in_cost" example:"true"`
	// CancelledCPFFee is the supplier's charge for the CPFs the cancellation burned, in
	// centavos. Only ever set on the cancellation's refund line, and part of what is paid
	// for it: the line's amount is the credit plus this fee.
	CancelledCPFFee *int `json:"cancelled_cpf_fee" example:"12000"`
	// Reviewed says somebody already checked this line while reconciling. Both lines of an
	// issuance that was created and cancelled in the same period carry the same value: the
	// flag is on the issuance, and the two lines are two views of it.
	Reviewed bool `json:"reviewed" example:"false"`
}

// SupplierBalanceResponse is one row of the "Vendas > Fornecedores" table: how many miles
// are owed to the administrator of a given account for a period, and the statement of the
// issuances behind that figure.
type SupplierBalanceResponse struct {
	// GroupKey and GroupLabel identify the row itself, whichever way the caller asked the
	// view to be grouped. The account fields below stay populated so a client that predates
	// group_by keeps working; on an administrator-grouped response they describe one of the
	// administrator's accounts, not the row, and GroupKey is the thing to key on.
	GroupKey   string `json:"group_key"`
	GroupLabel string `json:"group_label"`
	// AccountCount is how many accounts fed this row - always 1 when grouped by account.
	AccountCount int `json:"account_count" example:"3"`

	AccountID           string  `json:"account_id"`
	AccountLabel        string  `json:"account_label"`
	LoyaltyProgramName  string  `json:"loyalty_program_name"`
	LoyaltyProgramColor string  `json:"loyalty_program_color"`
	AdministratorID     *string `json:"administrator_id"`
	AdministratorName   *string `json:"administrator_name"`

	// ExportCounter is the administrator's supplier-PDF export count, present only on an
	// administrator-grouped row - the number lives on the person, not the account.
	ExportCounter *int `json:"export_counter,omitempty"`

	IssuedPoints   int `json:"issued_points"`
	RefundedPoints int `json:"refunded_points"`
	NetPoints      int `json:"net_points"`

	// Issuances is every line that produced the totals above, in chronological order.
	Issuances []SupplierIssuanceResponse `json:"issuances"`
}

// IncrementSupplierExportCounterRequest bumps an administrator's supplier-PDF export counter by
// one, called just before the download so the number in the file name advances per export.
type IncrementSupplierExportCounterRequest struct {
	AdministratorID string `json:"administrator_id" validate:"required,uuid"`
}

// SetSupplierExportCounterRequest overwrites an administrator's counter with an exact value, for
// correcting it or starting a fresh sequence by hand.
type SetSupplierExportCounterRequest struct {
	AdministratorID string `json:"administrator_id" validate:"required,uuid"`
	Counter         int    `json:"counter" validate:"min=0"`
}

// SupplierExportCounterResponse carries the administrator's counter after the change.
type SupplierExportCounterResponse struct {
	Counter int `json:"counter"`
}

// BulkIncrementSupplierExportCounterRequest bumps several administrators' counters at once, for
// the "all suppliers" PDF that covers many administrators in one document.
type BulkIncrementSupplierExportCounterRequest struct {
	AdministratorIDs []string `json:"administrator_ids" validate:"required,min=1,dive,uuid"`
}

// BulkSupplierExportCounterResponse reports how many administrators were incremented.
type BulkSupplierExportCounterResponse struct {
	Updated int `json:"updated"`
}
