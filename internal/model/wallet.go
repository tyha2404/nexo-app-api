package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type WalletType string

const (
	WalletTypeCash    WalletType = "CASH"
	WalletTypeBank    WalletType = "BANK"
	WalletTypeEWallet WalletType = "E_WALLET"
	WalletTypeSavings WalletType = "SAVINGS"
	WalletTypeCredit  WalletType = "CREDIT"
	WalletTypeJar     WalletType = "JAR"
	// WalletTypeCD is a certificate of deposit (chứng chỉ tiền gửi).
	WalletTypeCD WalletType = "CD"
	// WalletTypeStock is a stock / fund account; its balance is the market value the user keeps updated.
	WalletTypeStock WalletType = "STOCK"
	// WalletTypeOtherAsset is any other held asset (gold, crypto, ...).
	WalletTypeOtherAsset WalletType = "OTHER_ASSET"
)

// WalletGroup is how a wallet type counts in the balance breakdown.
type WalletGroup string

const (
	WalletGroupAvailable  WalletGroup = "AVAILABLE"  // money that can be spent now
	WalletGroupSavings    WalletGroup = "SAVINGS"    // savings deposits
	WalletGroupInvestment WalletGroup = "INVESTMENT" // CDs, stocks / funds, other held assets
	WalletGroupCredit     WalletGroup = "CREDIT"     // credit cards (a liability)
)

// Group is the breakdown group of the wallet type (unknown types count as available).
func (t WalletType) Group() WalletGroup {
	switch t {
	case WalletTypeSavings:
		return WalletGroupSavings
	case WalletTypeCD, WalletTypeStock, WalletTypeOtherAsset:
		return WalletGroupInvestment
	case WalletTypeCredit:
		return WalletGroupCredit
	default:
		return WalletGroupAvailable
	}
}

type AllocationPreset string

const (
	AllocationPreset503020 AllocationPreset = "50_30_20"
	AllocationPreset6Jars  AllocationPreset = "6_JARS"
	AllocationPresetCustom AllocationPreset = "CUSTOM"
)

// BaseCurrency is the user's base currency: wallet summaries' TotalBalance is
// expressed in it and it is the default currency of a new wallet.
const BaseCurrency = "VND"

type Wallet struct {
	ID                uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	UserID            uuid.UUID  `gorm:"type:uuid;not null;index" json:"userId"`
	Name              string     `gorm:"type:varchar(100);not null" json:"name"`
	Type              WalletType `gorm:"type:varchar(20);not null;default:'CASH'" json:"type"`
	Balance           float64    `gorm:"type:numeric(15,2);not null;default:0.00" json:"balance"`
	Currency          string     `gorm:"type:varchar(10);default:'VND'" json:"currency"`
	Icon              string     `gorm:"type:varchar(50)" json:"icon"`
	JarCategory       *string    `gorm:"type:varchar(50)" json:"jarCategory,omitempty"`
	AllocationPercent float64    `gorm:"type:numeric(5,2);default:0.00" json:"allocationPercent"`
	// MaturityDate and InterestRate (% per year) describe a term deposit / CD.
	MaturityDate      *time.Time `gorm:"type:date" json:"maturityDate,omitempty"`
	InterestRate      *float64   `gorm:"type:numeric(5,2)" json:"interestRate,omitempty"`
	IsIncludedInTotal bool       `gorm:"type:boolean;default:true" json:"isIncludedInTotal"`
	CreditLimit       *float64   `gorm:"type:numeric(15,2);default:0.00" json:"creditLimit,omitempty"`
	StatementDay      *int       `gorm:"type:int;default:0" json:"statementDay,omitempty"`
	DueDay            *int       `gorm:"type:int;default:0" json:"dueDay,omitempty"`
	StatementBalance  *float64   `gorm:"type:numeric(15,2);default:0.00" json:"statementBalance,omitempty"`
	MinimumPayment    *float64   `gorm:"type:numeric(15,2);default:0.00" json:"minimumPayment,omitempty"`
	PreviousBalance   *float64   `gorm:"type:numeric(15,2);default:0.00" json:"previousBalance,omitempty"`
	CreatedAt         time.Time  `gorm:"default:CURRENT_TIMESTAMP" json:"createdAt"`
	UpdatedAt         time.Time  `gorm:"default:CURRENT_TIMESTAMP" json:"updatedAt"`
	DeletedAt         DeletedAt  `gorm:"index" json:"deletedAt,omitempty" swaggertype:"string"`

	User *User `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`
}

type WalletTransfer struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	UserID       uuid.UUID `gorm:"type:uuid;not null;index" json:"userId"`
	FromWalletID uuid.UUID `gorm:"type:uuid;not null;index" json:"fromWalletId"`
	ToWalletID   uuid.UUID `gorm:"type:uuid;not null;index" json:"toWalletId"`
	Amount       float64   `gorm:"type:numeric(15,2);not null" json:"amount"`
	Fee          float64   `gorm:"type:numeric(15,2);default:0.00" json:"fee"`
	Note         *string   `gorm:"type:text" json:"note,omitempty"`
	TransferDate time.Time `gorm:"type:date;not null" json:"transferDate"`
	CreatedAt    time.Time `gorm:"default:CURRENT_TIMESTAMP" json:"createdAt"`
	UpdatedAt    time.Time `gorm:"default:CURRENT_TIMESTAMP" json:"updatedAt"`
	DeletedAt    DeletedAt `gorm:"index" json:"deletedAt,omitempty" swaggertype:"string"`

	FromWallet *Wallet `gorm:"foreignKey:FromWalletID;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT"`
	ToWallet   *Wallet `gorm:"foreignKey:ToWalletID;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT"`
}

func (w *Wallet) BeforeCreate(tx *gorm.DB) (err error) {
	if w.ID == uuid.Nil {
		w.ID, err = uuid.NewV7()
	}
	return err
}

func (wt *WalletTransfer) BeforeCreate(tx *gorm.DB) (err error) {
	if wt.ID == uuid.Nil {
		wt.ID, err = uuid.NewV7()
	}
	return err
}
