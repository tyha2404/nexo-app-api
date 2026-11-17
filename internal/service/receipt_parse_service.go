package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tyha2404/nexo-app-api/internal/config"
	"github.com/tyha2404/nexo-app-api/internal/dto"
	"github.com/tyha2404/nexo-app-api/internal/model"
	"github.com/tyha2404/nexo-app-api/internal/repository"
	"go.uber.org/zap"
)

// ErrReceiptParseFailed indicates the AI service could not parse the image.
var ErrReceiptParseFailed = errors.New("failed to parse transaction image")

// ReceiptParseService extracts structured transaction data from receipt photos
// or bank transfer / investment screenshots using a vision-capable LLM.
type ReceiptParseService interface {
	ParseImage(ctx context.Context, userID uuid.UUID, imageBytes []byte, mimeType string) (*dto.ParseTransactionImageResponse, error)
}

type receiptParseService struct {
	cfg          *config.Config
	categoryRepo repository.CategoryRepo
	walletRepo   repository.WalletRepository
	httpClient   *http.Client
	logger       *zap.Logger
}

// NewReceiptParseService creates a ReceiptParseService backed by NineRouter.
func NewReceiptParseService(
	cfg *config.Config,
	categoryRepo repository.CategoryRepo,
	walletRepo repository.WalletRepository,
	logger *zap.Logger,
) ReceiptParseService {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &receiptParseService{
		cfg:          cfg,
		categoryRepo: categoryRepo,
		walletRepo:   walletRepo,
		httpClient:   &http.Client{Timeout: 45 * time.Second},
		logger:       logger,
	}
}

type visionChatRequest struct {
	Model          string              `json:"model"`
	Messages       []visionChatMessage `json:"messages"`
	Temperature    float64             `json:"temperature"`
	ResponseFormat *responseFormat     `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type visionChatMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type visionContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *visionImageURL `json:"image_url,omitempty"`
}

type visionImageURL struct {
	URL string `json:"url"`
}

type visionChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (s *receiptParseService) ParseImage(
	ctx context.Context,
	userID uuid.UUID,
	imageBytes []byte,
	mimeType string,
) (*dto.ParseTransactionImageResponse, error) {
	if len(imageBytes) == 0 {
		return nil, fmt.Errorf("%w: empty image", ErrReceiptParseFailed)
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}

	categories, err := s.categoryRepo.List(ctx, userID, "", 100, 0)
	if err != nil {
		s.logger.Warn("failed to load categories for receipt parse", zap.Error(err))
		categories = nil
	}

	wallets, err := s.walletRepo.ListByUserID(ctx, userID)
	if err != nil {
		s.logger.Warn("failed to load wallets for receipt parse", zap.Error(err))
		wallets = nil
	}

	prompt := buildReceiptParsePrompt(categories, wallets, time.Now().UTC())
	dataURL := fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(imageBytes))

	modelName := s.cfg.NineRouterModel
	if modelName == "" {
		modelName = "gemini-2.5-flash"
	}

	reqBody := visionChatRequest{
		Model:       modelName,
		Temperature: 0.1,
		ResponseFormat: &responseFormat{
			Type: "json_object",
		},
		Messages: []visionChatMessage{
			{
				Role:    "system",
				Content: prompt,
			},
			{
				Role: "user",
				Content: []visionContentPart{
					{
						Type: "text",
						Text: "Analyze this receipt or bank transfer / investment screenshot and return the JSON object.",
					},
					{
						Type:     "image_url",
						ImageURL: &visionImageURL{URL: dataURL},
					},
				},
			},
		},
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("%w: marshal request: %v", ErrReceiptParseFailed, err)
	}

	endpoint := strings.TrimRight(s.cfg.NineRouterURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("%w: create request: %v", ErrReceiptParseFailed, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if s.cfg.NineRouterAPIKey != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.NineRouterAPIKey)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: upstream error: %v", ErrReceiptParseFailed, err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: read response: %v", ErrReceiptParseFailed, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: status %d: %s", ErrReceiptParseFailed, resp.StatusCode, string(bodyBytes))
	}

	var chatResp visionChatResponse
	if err := json.Unmarshal(bodyBytes, &chatResp); err != nil {
		return nil, fmt.Errorf("%w: decode response: %v", ErrReceiptParseFailed, err)
	}
	if chatResp.Error != nil {
		return nil, fmt.Errorf("%w: %s", ErrReceiptParseFailed, chatResp.Error.Message)
	}
	if len(chatResp.Choices) == 0 {
		return nil, fmt.Errorf("%w: empty choices", ErrReceiptParseFailed)
	}

	rawContent := cleanJSONMarkdown(chatResp.Choices[0].Message.Content)
	var parsed dto.ParseTransactionImageResponse
	if err := json.Unmarshal([]byte(rawContent), &parsed); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON from AI: %v", ErrReceiptParseFailed, err)
	}

	normalizeParsedResponse(&parsed, categories, wallets)
	return &parsed, nil
}

func buildReceiptParsePrompt(categories []model.Category, wallets []model.Wallet, now time.Time) string {
	var catLines []string
	for _, c := range categories {
		catLines = append(catLines, fmt.Sprintf("- id=%s name=%q type=%s", c.ID.String(), c.Name, c.Type))
	}
	var walletLines []string
	for _, w := range wallets {
		walletLines = append(walletLines, fmt.Sprintf("- id=%s name=%q type=%s", w.ID.String(), w.Name, w.Type))
	}

	return fmt.Sprintf(`You are a financial receipt and bank transfer screenshot parser for a personal finance app.
Current UTC time: %s

Extract transaction details from the image and return ONLY a valid JSON object with these fields:
{
  "type": "EXPENSE" | "INCOME" | "INVESTMENT",
  "amount": number (positive, in VND or the currency shown, no separators),
  "transactionDate": "YYYY-MM-DDTHH:mm:ssZ" (ISO 8601; if time is missing use T00:00:00Z; if date is missing use today),
  "description": string (concise merchant name, transfer note, or asset name, max 120 chars),
  "categoryId": string | null (UUID from the user's categories below that best matches),
  "walletId": string | null (UUID from the user's wallets below if bank/wallet name matches, else null),
  "status": "HOLDING" | "SOLD" | null (only when type is INVESTMENT; otherwise null),
  "tags": string[] (optional 0-3 short tags),
  "confidence": number (0.0 to 1.0),
  "rawNotes": string (brief note if anything was ambiguous)
}

Classification rules:
- EXPENSE: retail receipts, food/coffee bills, outgoing bank transfers, QR payments, e-wallet payments.
- INCOME: incoming bank transfers ("nhận tiền", "+"), salary, refunds, interest payouts.
- INVESTMENT: stock/ETF/crypto buy or sell confirmations, gold purchase, term deposit/savings opening.

User Categories:
%s

User Wallets:
%s`,
		now.Format(time.RFC3339),
		strings.Join(catLines, "\n"),
		strings.Join(walletLines, "\n"),
	)
}

func cleanJSONMarkdown(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	return strings.TrimSpace(s)
}

func normalizeParsedResponse(
	parsed *dto.ParseTransactionImageResponse,
	categories []model.Category,
	wallets []model.Wallet,
) {
	switch strings.ToUpper(parsed.Type) {
	case "INCOME", "EXPENSE", "INVESTMENT":
		parsed.Type = strings.ToUpper(parsed.Type)
	default:
		parsed.Type = "EXPENSE"
	}

	if parsed.Type != "INVESTMENT" {
		parsed.Status = nil
	} else if parsed.Status == nil || (*parsed.Status != "HOLDING" && *parsed.Status != "SOLD") {
		holding := "HOLDING"
		parsed.Status = &holding
	}

	if parsed.CategoryID != nil {
		valid := false
		for _, c := range categories {
			if c.ID == *parsed.CategoryID {
				valid = true
				break
			}
		}
		if !valid {
			parsed.CategoryID = nil
		}
	}

	if parsed.WalletID != nil {
		valid := false
		for _, w := range wallets {
			if w.ID == *parsed.WalletID {
				valid = true
				break
			}
		}
		if !valid {
			parsed.WalletID = nil
		}
	}
}
