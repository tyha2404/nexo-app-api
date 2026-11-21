package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tyha2404/nexo-app-api/internal/config"
	"github.com/tyha2404/nexo-app-api/internal/model"
	"github.com/tyha2404/nexo-app-api/internal/repository"
	"go.uber.org/zap"
)

type receiptStubCategoryRepo struct {
	categories []model.Category
}

func (s *receiptStubCategoryRepo) Create(context.Context, *model.Category) error { return nil }
func (s *receiptStubCategoryRepo) GetByIDForUser(context.Context, uuid.UUID, uuid.UUID) (*model.Category, error) {
	return nil, nil
}
func (s *receiptStubCategoryRepo) List(context.Context, uuid.UUID, string, int, int) ([]model.Category, error) {
	return s.categories, nil
}
func (s *receiptStubCategoryRepo) ListWithTotal(context.Context, uuid.UUID, string, int, int) ([]model.Category, int64, error) {
	return s.categories, int64(len(s.categories)), nil
}
func (s *receiptStubCategoryRepo) UpdateFieldsForUser(context.Context, uuid.UUID, uuid.UUID, map[string]interface{}) error {
	return nil
}
func (s *receiptStubCategoryRepo) DeleteForUser(context.Context, uuid.UUID, uuid.UUID) error {
	return nil
}

type receiptStubWalletRepo struct {
	repository.WalletRepository
	wallets []model.Wallet
}

func (s *receiptStubWalletRepo) Create(context.Context, *model.Wallet) error { return nil }
func (s *receiptStubWalletRepo) GetByIDForUser(context.Context, uuid.UUID, uuid.UUID) (*model.Wallet, error) {
	return nil, nil
}
func (s *receiptStubWalletRepo) ListByUserID(context.Context, uuid.UUID) ([]model.Wallet, error) {
	return s.wallets, nil
}
func (s *receiptStubWalletRepo) Update(context.Context, *model.Wallet, bool) error  { return nil }
func (s *receiptStubWalletRepo) Delete(context.Context, uuid.UUID, uuid.UUID) error { return nil }

func TestReceiptParseService_ParseImage(t *testing.T) {
	userID := uuid.New()
	catID := uuid.New()
	walletID := uuid.New()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/chat/completions", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": "```json\n" + `{
							"type": "EXPENSE",
							"amount": 65000,
							"transactionDate": "2026-11-17T08:30:00Z",
							"description": "Highlands Coffee",
							"categoryId": "` + catID.String() + `",
							"walletId": "` + walletID.String() + `",
							"confidence": 0.95
						}` + "\n```",
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	cfg := &config.Config{
		NineRouterURL:    server.URL + "/v1/",
		NineRouterAPIKey: "test-key",
		NineRouterModel:  "gemini-2.5-flash",
	}
	svc := NewReceiptParseService(
		cfg,
		&receiptStubCategoryRepo{categories: []model.Category{{ID: catID, Name: "Cafe", Type: "EXPENSE"}}},
		&receiptStubWalletRepo{wallets: []model.Wallet{{ID: walletID, Name: "Techcombank"}}},
		zap.NewNop(),
	)

	res, err := svc.ParseImage(context.Background(), userID, []byte("fake-jpeg"), "image/jpeg")
	require.NoError(t, err)
	assert.Equal(t, "EXPENSE", res.Type)
	assert.Equal(t, float64(65000), res.Amount)
	assert.Equal(t, "Highlands Coffee", res.Description)
	require.NotNil(t, res.CategoryID)
	assert.Equal(t, catID, *res.CategoryID)
	require.NotNil(t, res.WalletID)
	assert.Equal(t, walletID, *res.WalletID)
	assert.Nil(t, res.Status)
}
