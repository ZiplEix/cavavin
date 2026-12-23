package model

import "strings"

const (
	ColorRed       = "red"
	ColorWhite     = "white"
	ColorRose      = "rose"
	ColorSparkling = "sparkling"
	ColorSweet     = "sweet"
)

func ValidColor(c string) bool {
	switch c {
	case "", ColorRed, ColorWhite, ColorRose, ColorSparkling, ColorSweet:
		return true
	default:
		return false
	}
}

type Bottle struct {
	ID           int64   `json:"id"`
	UserID       int64   `json:"user_id"`
	Barcode      string  `json:"barcode"`
	Name         string  `json:"name"`
	DisplayName  string  `json:"display_name"`
	Producer     string  `json:"producer"`
	Color        string  `json:"color"`
	Region       string  `json:"region"`
	Vintage      *int    `json:"vintage,omitempty"`
	Quantity     int     `json:"quantity"`
	Location     string  `json:"location"`
	GiftedBy     string  `json:"gifted_by"`
	PurchaseDate string  `json:"purchase_date"`
	PriceCents   *int    `json:"price_cents,omitempty"`
	DrinkFrom    *int    `json:"drink_from,omitempty"`
	DrinkUntil   *int    `json:"drink_until,omitempty"`
	Notes        string  `json:"notes"`
	ImageURL     string  `json:"image_url"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
}

func (b Bottle) EffectiveName() string {
	if s := strings.TrimSpace(b.DisplayName); s != "" {
		return s
	}
	return b.Name
}

type BottleFilter struct {
	Query        string
	Color        string
	Region       string
	Producer     string
	Location     string
	GiftedBy     string
	Vintage      *int
	ReadyToDrink bool
	InStockOnly  bool
	Sort         string
}

type AvailableFilters struct {
	Colors          []string `json:"colors"`
	Regions         []string `json:"regions"`
	Producers       []string `json:"producers"`
	Locations       []string `json:"locations"`
	GiftedBy        []string `json:"gifted_by"`
	Vintages        []int    `json:"vintages"`
	HasReadyToDrink bool     `json:"has_ready_to_drink"`
}

type BarcodeLookup struct {
	Barcode         string   `json:"barcode"`
	Found           bool     `json:"found"`
	Source          string   `json:"source"` // "local", "openfoodfacts", "none"
	Name            string   `json:"name"`
	DisplayName     string   `json:"display_name"`
	Producer        string   `json:"producer"`
	Color           string   `json:"color"`
	Region          string   `json:"region"`
	Vintage         *int     `json:"vintage,omitempty"`
	ImageURL        string   `json:"image_url"`
	ExistingBottles []Bottle `json:"existing_bottles"`
}
