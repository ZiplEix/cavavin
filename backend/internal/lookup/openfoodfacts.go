package lookup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"caveavin/backend/internal/model"
)

type LocalFinder interface {
	FindByBarcode(ctx context.Context, userID int64, barcode string) ([]model.Bottle, error)
}

type Service struct {
	local      LocalFinder
	httpClient *http.Client
	offBaseURL string
}

func NewService(local LocalFinder) *Service {
	return &Service{
		local: local,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		offBaseURL: "https://world.openfoodfacts.org",
	}
}

func (s *Service) WithBaseURL(baseURL string) *Service {
	s.offBaseURL = strings.TrimRight(baseURL, "/")
	return s
}

func (s *Service) Lookup(ctx context.Context, userID int64, barcode string) (model.BarcodeLookup, error) {
	ean := strings.TrimSpace(barcode)
	result := model.BarcodeLookup{
		Barcode:         ean,
		Source:          "none",
		ExistingBottles: []model.Bottle{},
	}
	if ean == "" {
		return result, nil
	}

	if s.local != nil {
		existing, err := s.local.FindByBarcode(ctx, userID, ean)
		if err != nil {
			return result, err
		}
		if len(existing) > 0 {
			first := existing[0]
			result.Found = true
			result.Source = "local"
			result.Name = first.Name
			result.DisplayName = first.DisplayName
			result.Producer = first.Producer
			result.Color = first.Color
			result.Region = first.Region
			result.Vintage = first.Vintage
			result.ImageURL = first.ImageURL
			result.ExistingBottles = existing
			return result, nil
		}
	}

	offRes, ok := s.queryOpenFoodFacts(ctx, ean)
	if ok {
		offRes.Barcode = ean
		offRes.ExistingBottles = result.ExistingBottles
		return offRes, nil
	}

	return result, nil
}

type offResponse struct {
	Status  int `json:"status"`
	Product struct {
		ProductName   string   `json:"product_name"`
		ProductNameFR string   `json:"product_name_fr"`
		Brands        string   `json:"brands"`
		Origins       string   `json:"origins"`
		OriginsFR     string   `json:"origins_fr"`
		Countries     string   `json:"countries"`
		Categories    string   `json:"categories"`
		CategoriesTag []string `json:"categories_tags"`
		ImageFrontURL string   `json:"image_front_url"`
	} `json:"product"`
}

func (s *Service) queryOpenFoodFacts(ctx context.Context, ean string) (model.BarcodeLookup, bool) {
	endpoint := fmt.Sprintf(
		"%s/api/v2/product/%s.json?fields=product_name,product_name_fr,brands,origins,origins_fr,countries,categories,categories_tags,image_front_url",
		s.offBaseURL,
		url.PathEscape(ean),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return model.BarcodeLookup{}, false
	}
	req.Header.Set("User-Agent", "CaveAVin/0.1 (personal cellar manager)")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return model.BarcodeLookup{}, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return model.BarcodeLookup{}, false
	}

	var payload offResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return model.BarcodeLookup{}, false
	}
	if payload.Status != 1 {
		return model.BarcodeLookup{}, false
	}

	name := strings.TrimSpace(payload.Product.ProductNameFR)
	if name == "" {
		name = strings.TrimSpace(payload.Product.ProductName)
	}
	if name == "" {
		return model.BarcodeLookup{}, false
	}

	region := strings.TrimSpace(payload.Product.OriginsFR)
	if region == "" {
		region = strings.TrimSpace(payload.Product.Origins)
	}

	return model.BarcodeLookup{
		Barcode:  ean,
		Found:    true,
		Source:   "openfoodfacts",
		Name:     name,
		Producer: strings.TrimSpace(payload.Product.Brands),
		Region:   region,
		Color:    inferColor(payload.Product.CategoriesTag, payload.Product.Categories, name),
		ImageURL: strings.TrimSpace(payload.Product.ImageFrontURL),
	}, true
}

func inferColor(tags []string, categories, name string) string {
	joined := strings.ToLower(strings.Join(tags, " ") + " " + categories + " " + name)
	switch {
	case strings.Contains(joined, "champagne"),
		strings.Contains(joined, "crémant"),
		strings.Contains(joined, "cremant"),
		strings.Contains(joined, "sparkling"),
		strings.Contains(joined, "effervescent"),
		strings.Contains(joined, "prosecco"),
		strings.Contains(joined, "mousseux"):
		return model.ColorSparkling
	case strings.Contains(joined, "liquoreux"),
		strings.Contains(joined, "sauternes"),
		strings.Contains(joined, "moelleux"),
		strings.Contains(joined, "sweet-wine"):
		return model.ColorSweet
	case strings.Contains(joined, "rose-wine"),
		strings.Contains(joined, "rosé"),
		strings.Contains(joined, "vin-rose"):
		return model.ColorRose
	case strings.Contains(joined, "white-wine"),
		strings.Contains(joined, "vin-blanc"),
		strings.Contains(joined, "blanc"):
		return model.ColorWhite
	case strings.Contains(joined, "red-wine"),
		strings.Contains(joined, "vin-rouge"),
		strings.Contains(joined, "rouge"):
		return model.ColorRed
	default:
		return model.ColorRed
	}
}
