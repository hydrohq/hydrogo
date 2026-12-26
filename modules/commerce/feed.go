package commerce

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	stdhtml "html"
	"strings"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
)

// MerchantFeedProvider builds the live product catalog snapshot rendered by
// the Google Merchant Center RSS 2.0 XML endpoint.
type MerchantFeedProvider func(ctx context.Context) (MerchantFeed, error)

// MerchantFeed describes a store's Google Merchant Center product feed.
type MerchantFeed struct {
	Title       string
	Link        string
	Description string
	Items       []MerchantFeedItem
}

// MerchantFeedItem is one sellable SKU (a variant, or a variantless product)
// in Google Merchant Center's RSS 2.0 product data specification.
type MerchantFeedItem struct {
	ID                   string
	ItemGroupID          string
	Title                string
	Description          string
	Link                 string
	ImageLink            string
	AdditionalImageLinks []string
	Available            int
	PriceCents           int64
	CompareAtCents       int64
	Currency             string
	Brand                string
	GTIN                 string
	MPN                  string
	Condition            string
	ProductType          string
	Size                 string
	Color                string
}

type rssMerchantDocument struct {
	XMLName xml.Name           `xml:"rss"`
	Version string             `xml:"version,attr"`
	Google  string             `xml:"xmlns:g,attr"`
	Channel rssMerchantChannel `xml:"channel"`
}

type rssMerchantChannel struct {
	Title       string            `xml:"title"`
	Link        string            `xml:"link"`
	Description string            `xml:"description"`
	Items       []rssMerchantItem `xml:"item"`
}

type rssMerchantItem struct {
	ID                   string   `xml:"g:id"`
	ItemGroupID          string   `xml:"g:item_group_id,omitempty"`
	Title                string   `xml:"g:title"`
	Description          string   `xml:"g:description"`
	Link                 string   `xml:"g:link"`
	ImageLink            string   `xml:"g:image_link"`
	AdditionalImageLinks []string `xml:"g:additional_image_link,omitempty"`
	Condition            string   `xml:"g:condition"`
	Availability         string   `xml:"g:availability"`
	Price                string   `xml:"g:price"`
	SalePrice            string   `xml:"g:sale_price,omitempty"`
	Brand                string   `xml:"g:brand,omitempty"`
	GTIN                 string   `xml:"g:gtin,omitempty"`
	MPN                  string   `xml:"g:mpn,omitempty"`
	IdentifierExists     string   `xml:"g:identifier_exists,omitempty"`
	ProductType          string   `xml:"g:product_type,omitempty"`
	Size                 string   `xml:"g:size,omitempty"`
	Color                string   `xml:"g:color,omitempty"`
	Inventory            *int     `xml:"g:inventory,omitempty"`
}

// RenderMerchantFeed serializes feed as a Google Merchant Center RSS 2.0 XML
// document. Incomplete or non-positive-priced items are skipped so a partial
// catalog entry never invalidates the whole feed.
func RenderMerchantFeed(feed MerchantFeed) ([]byte, error) {
	return renderProductFeed(feed, false)
}

// RenderMetaCatalogFeed serializes feed as a Meta Commerce Manager RSS 2.0 XML
// catalog document (/feeds/meta-catalog.xml), adding g:color and exact
// g:inventory stock counts plus Meta's spaced availability labels.
func RenderMetaCatalogFeed(feed MerchantFeed) ([]byte, error) {
	return renderProductFeed(feed, true)
}

func renderProductFeed(feed MerchantFeed, meta bool) ([]byte, error) {
	title := sanitizeXMLRunes(PlainFeedText(feed.Title), 150)
	if title == "" {
		title = "Store"
	}
	link := sanitizeXMLRunes(strings.TrimSpace(feed.Link), 2000)
	description := sanitizeXMLRunes(PlainFeedText(feed.Description), 1000)
	if description == "" {
		description = title
	}

	items := make([]rssMerchantItem, 0, len(feed.Items))
	seenIDs := make(map[string]struct{}, len(feed.Items))
	for _, raw := range feed.Items {
		id := sanitizeXMLRunes(strings.TrimSpace(raw.ID), 50)
		itemTitle := sanitizeXMLRunes(PlainFeedText(raw.Title), 150)
		itemLink := sanitizeXMLRunes(strings.TrimSpace(raw.Link), 2000)
		imageLink := sanitizeXMLRunes(strings.TrimSpace(raw.ImageLink), 2000)
		if id == "" || itemTitle == "" || itemLink == "" || imageLink == "" || raw.PriceCents <= 0 {
			continue
		}
		if _, duplicate := seenIDs[id]; duplicate {
			continue
		}
		seenIDs[id] = struct{}{}

		itemDesc := sanitizeXMLRunes(PlainFeedText(raw.Description), 5000)
		if itemDesc == "" {
			itemDesc = itemTitle
		}

		currency := strings.ToUpper(strings.TrimSpace(raw.Currency))
		if len(currency) != 3 {
			currency = "TRY"
		}

		priceStr := formatFeedMoney(raw.PriceCents, currency)
		salePriceStr := ""
		if raw.CompareAtCents > raw.PriceCents {
			priceStr = formatFeedMoney(raw.CompareAtCents, currency)
			salePriceStr = formatFeedMoney(raw.PriceCents, currency)
		}

		availability := "out_of_stock"
		if meta {
			availability = "out of stock"
		}
		if raw.Available > 0 {
			availability = "in_stock"
			if meta {
				availability = "in stock"
			}
		}

		var inventory *int
		if meta {
			qty := raw.Available
			if qty < 0 {
				qty = 0
			}
			inventory = &qty
		}

		condition := strings.ToLower(strings.TrimSpace(raw.Condition))
		if condition != "new" && condition != "refurbished" && condition != "used" {
			condition = "new"
		}

		var extraImages []string
		seenImages := map[string]struct{}{imageLink: {}}
		for _, extra := range raw.AdditionalImageLinks {
			cleaned := sanitizeXMLRunes(strings.TrimSpace(extra), 2000)
			if cleaned == "" {
				continue
			}
			if _, exists := seenImages[cleaned]; exists {
				continue
			}
			seenImages[cleaned] = struct{}{}
			extraImages = append(extraImages, cleaned)
			if len(extraImages) == 10 {
				break
			}
		}

		gtin := sanitizeXMLRunes(strings.TrimSpace(raw.GTIN), 50)
		mpn := sanitizeXMLRunes(strings.TrimSpace(raw.MPN), 70)
		identifierExists := ""
		if gtin == "" && mpn == "" {
			identifierExists = "false"
		}

		items = append(items, rssMerchantItem{
			ID:                   id,
			ItemGroupID:          sanitizeXMLRunes(strings.TrimSpace(raw.ItemGroupID), 50),
			Title:                itemTitle,
			Description:          itemDesc,
			Link:                 itemLink,
			ImageLink:            imageLink,
			AdditionalImageLinks: extraImages,
			Condition:            condition,
			Availability:         availability,
			Price:                priceStr,
			SalePrice:            salePriceStr,
			Brand:                sanitizeXMLRunes(PlainFeedText(raw.Brand), 70),
			GTIN:                 gtin,
			MPN:                  mpn,
			IdentifierExists:     identifierExists,
			ProductType:          sanitizeXMLRunes(PlainFeedText(raw.ProductType), 750),
			Size:                 sanitizeXMLRunes(PlainFeedText(raw.Size), 100),
			Color:                sanitizeXMLRunes(PlainFeedText(raw.Color), 100),
			Inventory:            inventory,
		})
	}

	doc := rssMerchantDocument{
		Version: "2.0",
		Google:  "http://base.google.com/ns/1.0",
		Channel: rssMerchantChannel{
			Title:       title,
			Link:        link,
			Description: description,
			Items:       items,
		},
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("encode merchant feed xml: %w", err)
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func formatFeedMoney(cents int64, currency string) string {
	if cents < 0 {
		cents = 0
	}
	return fmt.Sprintf("%d.%02d %s", cents/100, cents%100, currency)
}

// PlainFeedText strips HTML markup, decodes HTML entities and collapses
// whitespace into a single-spaced plain string suitable for XML product feeds.
func PlainFeedText(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	tokenizer := xhtml.NewTokenizer(strings.NewReader(value))
	var out strings.Builder
	skip := ""
	for {
		switch tokenizer.Next() {
		case xhtml.ErrorToken:
			decoded := stdhtml.UnescapeString(out.String())
			return strings.Join(strings.Fields(decoded), " ")
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			tok := tokenizer.Token()
			if tok.Data == "script" || tok.Data == "style" || tok.Data == "svg" {
				skip = tok.Data
			} else if skip == "" {
				out.WriteByte(' ')
			}
		case xhtml.EndTagToken:
			tok := tokenizer.Token()
			if tok.Data == skip {
				skip = ""
			} else if skip == "" {
				out.WriteByte(' ')
			}
		case xhtml.TextToken:
			if skip == "" {
				out.Write(tokenizer.Text())
				out.WriteByte(' ')
			}
		}
	}
}

func sanitizeXMLRunes(value string, maxRunes int) string {
	value = strings.ToValidUTF8(strings.TrimSpace(value), "")
	if value == "" {
		return ""
	}
	var out strings.Builder
	out.Grow(len(value))
	count := 0
	for len(value) > 0 {
		r, size := utf8.DecodeRuneInString(value)
		value = value[size:]
		if r == utf8.RuneError && size == 1 {
			continue
		}
		if !validXML10Rune(r) {
			continue
		}
		out.WriteRune(r)
		count++
		if maxRunes > 0 && count >= maxRunes {
			break
		}
	}
	return strings.TrimSpace(out.String())
}

func validXML10Rune(r rune) bool {
	return r == 0x09 ||
		r == 0x0A ||
		r == 0x0D ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
}
