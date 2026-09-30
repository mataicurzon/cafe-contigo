package domain

import (
	"encoding/json"
	"time"
)

type MenuItem struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	PriceAmount  int32           `json:"priceAmount"`
	Category     string          `json:"category"`
	SortOrder    int32           `json:"sortOrder"`
	IsAvailable  bool            `json:"isAvailable"`
	OptionSchema json.RawMessage `json:"optionSchema"`
	PhotoAssetID *string         `json:"photoAssetID"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}

type MenuItemChanges struct {
	Name         *string
	Description  *string
	PriceAmount  *int32
	Category     *string
	SortOrder    *int32
	IsAvailable  *bool
	OptionSchema json.RawMessage
}
