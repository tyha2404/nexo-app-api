package dto

import "github.com/google/uuid"

// ParseTransactionImageResponse holds the structured transaction draft extracted by AI
// from a receipt photo or bank transfer / investment screenshot.
type ParseTransactionImageResponse struct {
	Type            string     `json:"type" example:"EXPENSE"`
	Amount          float64    `json:"amount" example:"150000"`
	TransactionDate string     `json:"transactionDate" example:"2026-11-17T10:30:00Z"`
	Description     string     `json:"description" example:"Highlands Coffee"`
	CategoryID      *uuid.UUID `json:"categoryId,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	WalletID        *uuid.UUID `json:"walletId,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Status          *string    `json:"status,omitempty" example:"HOLDING"`
	Tags            []string   `json:"tags,omitempty"`
	Confidence      float64    `json:"confidence" example:"0.92"`
	RawNotes        string     `json:"rawNotes,omitempty"`
}
