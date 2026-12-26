package commerce

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestRenderMerchantFeed(t *testing.T) {
	raw, err := RenderMerchantFeed(MerchantFeed{
		Title:       "Regional Artisanal Dairy",
		Link:        "https://shop.example.test",
		Description: "Aged cheeses and raw highland honey.",
		Items: []MerchantFeedItem{
			{
				ID:                   "SKU-CHEESE-500",
				ItemGroupID:          "SKU-CHEESE",
				Title:                "Aged Wheel Cheese - 500 g",
				Description:          "Cave-aged <b>12 months</b> &amp; vacuum packed.\x00",
				Link:                 "https://shop.example.test/urun/aged-wheel-cheese",
				ImageLink:            "https://shop.example.test/catalog/cheese-main.webp",
				AdditionalImageLinks: []string{"https://shop.example.test/catalog/cheese-main.webp", "https://shop.example.test/catalog/cheese-cut.webp"},
				Available:            0,
				PriceCents:           45000,
				CompareAtCents:       52000,
				Currency:             "try",
				Brand:                "Regional Artisanal Dairy",
				ProductType:          "Aged Cheeses",
				Size:                 "500 g",
			},
			{
				ID:          "SKU-BARCODE-1",
				Title:       "Standard Jar Honey",
				Description: "",
				Link:        "https://shop.example.test/urun/jar-honey",
				ImageLink:   "https://shop.example.test/catalog/honey.webp",
				Available:   12,
				PriceCents:  89050,
				Currency:    "TRY",
				Brand:       "Regional Artisanal Dairy",
				GTIN:        "8690000000012",
			},
			{
				// Zero-priced items must be excluded from Merchant Center output.
				ID:         "SKU-FREE",
				Title:      "Draft Item",
				Link:       "https://shop.example.test/urun/draft",
				ImageLink:  "https://shop.example.test/catalog/draft.webp",
				PriceCents: 0,
			},
		},
	})
	if err != nil {
		t.Fatalf("RenderMerchantFeed failed: %v", err)
	}

	xmlStr := string(raw)
	if !strings.HasPrefix(xmlStr, xml.Header) {
		t.Fatalf("expected XML header, got %q", xmlStr)
	}
	if !strings.Contains(xmlStr, `xmlns:g="http://base.google.com/ns/1.0"`) {
		t.Fatalf("missing Google Base namespace: %s", xmlStr)
	}
	if strings.Contains(xmlStr, "SKU-FREE") {
		t.Fatalf("expected zero-price item to be skipped: %s", xmlStr)
	}

	type parsedMerchantItem struct {
		ID                   string   `xml:"http://base.google.com/ns/1.0 id"`
		ItemGroupID          string   `xml:"http://base.google.com/ns/1.0 item_group_id"`
		Title                string   `xml:"http://base.google.com/ns/1.0 title"`
		Description          string   `xml:"http://base.google.com/ns/1.0 description"`
		Link                 string   `xml:"http://base.google.com/ns/1.0 link"`
		ImageLink            string   `xml:"http://base.google.com/ns/1.0 image_link"`
		AdditionalImageLinks []string `xml:"http://base.google.com/ns/1.0 additional_image_link"`
		Condition            string   `xml:"http://base.google.com/ns/1.0 condition"`
		Availability         string   `xml:"http://base.google.com/ns/1.0 availability"`
		Price                string   `xml:"http://base.google.com/ns/1.0 price"`
		SalePrice            string   `xml:"http://base.google.com/ns/1.0 sale_price"`
		Brand                string   `xml:"http://base.google.com/ns/1.0 brand"`
		GTIN                 string   `xml:"http://base.google.com/ns/1.0 gtin"`
		MPN                  string   `xml:"http://base.google.com/ns/1.0 mpn"`
		IdentifierExists     string   `xml:"http://base.google.com/ns/1.0 identifier_exists"`
		ProductType          string   `xml:"http://base.google.com/ns/1.0 product_type"`
		Size                 string   `xml:"http://base.google.com/ns/1.0 size"`
	}
	var parsed struct {
		Channel struct {
			Title string               `xml:"title"`
			Items []parsedMerchantItem `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("generated XML did not parse cleanly: %v\n%s", err, xmlStr)
	}
	if len(parsed.Channel.Items) != 2 {
		t.Fatalf("got %d items, want 2", len(parsed.Channel.Items))
	}

	first := parsed.Channel.Items[0]
	if first.Availability != "out_of_stock" {
		t.Errorf("first availability = %q, want out_of_stock", first.Availability)
	}
	if first.Price != "520.00 TRY" || first.SalePrice != "450.00 TRY" {
		t.Errorf("first price/sale_price = %q / %q, want 520.00 TRY / 450.00 TRY", first.Price, first.SalePrice)
	}
	if first.Description != "Cave-aged 12 months & vacuum packed." {
		t.Errorf("first description = %q", first.Description)
	}
	if first.IdentifierExists != "false" {
		t.Errorf("custom item identifier_exists = %q, want false", first.IdentifierExists)
	}
	if len(first.AdditionalImageLinks) != 1 || first.AdditionalImageLinks[0] != "https://shop.example.test/catalog/cheese-cut.webp" {
		t.Errorf("additional images = %+v", first.AdditionalImageLinks)
	}

	second := parsed.Channel.Items[1]
	if second.Availability != "in_stock" {
		t.Errorf("second availability = %q, want in_stock", second.Availability)
	}
	if second.Price != "890.50 TRY" || second.SalePrice != "" {
		t.Errorf("second price/sale_price = %q / %q, want 890.50 TRY / empty", second.Price, second.SalePrice)
	}
	if second.IdentifierExists != "" || second.GTIN != "8690000000012" {
		t.Errorf("barcode item identifier_exists=%q gtin=%q", second.IdentifierExists, second.GTIN)
	}
	if second.Description != "Standard Jar Honey" {
		t.Errorf("empty description should fall back to title, got %q", second.Description)
	}
}

func TestRenderMetaCatalogFeed(t *testing.T) {
	data, err := RenderMetaCatalogFeed(MerchantFeed{
		Title: "Meta Store",
		Link:  "https://shop.example.test",
		Items: []MerchantFeedItem{
			{
				ID:          "SKU-BLUE-M",
				ItemGroupID: "SKU-GROUP",
				Title:       "Merino Sweater - M / Navy",
				Description: "<p>Soft <b>merino</b> wool.</p>",
				Link:        "https://shop.example.test/products/merino",
				ImageLink:   "https://shop.example.test/media/navy-m.webp",
				Available:   7,
				PriceCents:  129900,
				Currency:    "TRY",
				Brand:       "Meta Store",
				Size:        "M",
				Color:       "Navy",
			},
			{
				ID:         "SKU-OUT",
				Title:      "Sold Out Cap",
				Link:       "https://shop.example.test/products/cap",
				ImageLink:  "https://shop.example.test/media/cap.webp",
				Available:  -2,
				PriceCents: 35000,
				Currency:   "TRY",
			},
		},
	})
	if err != nil {
		t.Fatalf("RenderMetaCatalogFeed: %v", err)
	}
	var parsed struct {
		Channel struct {
			Items []struct {
				ID           string `xml:"id"`
				ItemGroupID  string `xml:"item_group_id"`
				Availability string `xml:"availability"`
				Inventory    *int   `xml:"inventory"`
				Color        string `xml:"color"`
				Size         string `xml:"size"`
				Price        string `xml:"price"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal meta xml: %v\n%s", err, string(data))
	}
	if len(parsed.Channel.Items) != 2 {
		t.Fatalf("item count = %d, want 2", len(parsed.Channel.Items))
	}
	inStock := parsed.Channel.Items[0]
	if inStock.Availability != "in stock" || inStock.Inventory == nil || *inStock.Inventory != 7 {
		t.Fatalf("in-stock item = %+v", inStock)
	}
	if inStock.ItemGroupID != "SKU-GROUP" || inStock.Color != "Navy" || inStock.Size != "M" {
		t.Fatalf("variant fields missing: %+v", inStock)
	}
	outStock := parsed.Channel.Items[1]
	if outStock.Availability != "out of stock" || outStock.Inventory == nil || *outStock.Inventory != 0 {
		t.Fatalf("out-of-stock item = %+v", outStock)
	}
}
