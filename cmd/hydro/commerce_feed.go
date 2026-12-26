package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/modules/commerce"
)

func (a *serveApp) commerceMerchantFeedProvider(svc commerce.Service) commerce.MerchantFeedProvider {
	return func(ctx context.Context) (commerce.MerchantFeed, error) {
		origin := strings.TrimRight(strings.TrimSpace(a.resolvedSiteURL()), "/")
		if origin == "" && strings.TrimSpace(a.cfg.HTTP.Address) != "" {
			origin = "http://" + strings.TrimSpace(a.cfg.HTTP.Address)
		}

		defaultCurrency := strings.TrimSpace(a.cfg.Commerce.Currencies.Default)
		if defaultCurrency == "" {
			defaultCurrency = "TRY"
		}

		storeTitle, storeDesc, brandName := a.resolveMerchantStoreMeta(ctx)
		pathTemplate := a.resolveProductPathTemplate()

		colSvc := a.collectionService
		products, err := listAllCollectionRecords(ctx, colSvc, "products")
		if err != nil {
			return commerce.MerchantFeed{}, err
		}
		if len(products) == 0 {
			return commerce.MerchantFeed{
				Title:       storeTitle,
				Link:        origin,
				Description: storeDesc,
			}, nil
		}

		categories, err := listAllCollectionRecords(ctx, colSvc, "categories")
		if err != nil {
			return commerce.MerchantFeed{}, err
		}
		variants, err := listAllCollectionRecords(ctx, colSvc, "variants")
		if err != nil {
			return commerce.MerchantFeed{}, err
		}
		galleryRows, err := listAllCollectionRecords(ctx, colSvc, "product_images")
		if err != nil {
			return commerce.MerchantFeed{}, err
		}

		catNames := make(map[string]string, len(categories)*2)
		for _, c := range categories {
			name := asFeedString(c.Data["name"])
			if name == "" {
				continue
			}
			catNames[c.ID] = name
			if slug := asFeedString(c.Data["slug"]); slug != "" {
				catNames[slug] = name
			}
		}

		type galleryEntry struct {
			url     string
			sort    float64
			isCover bool
		}
		imagesByProd := make(map[string][]galleryEntry)
		for _, row := range galleryRows {
			if strings.EqualFold(asFeedString(row.Data["kind"]), "video") {
				continue
			}
			pid := asRelationID(row.Data["product"])
			imgURL := resolveFeedMediaURL(origin, asFeedString(row.Data["image"]))
			if pid == "" || imgURL == "" {
				continue
			}
			isCover, _ := row.Data["is_cover"].(bool)
			imagesByProd[pid] = append(imagesByProd[pid], galleryEntry{
				url:     imgURL,
				sort:    asFeedFloat(row.Data["sort_order"]),
				isCover: isCover,
			})
		}
		for pid := range imagesByProd {
			list := imagesByProd[pid]
			sort.SliceStable(list, func(i, j int) bool {
				if list[i].isCover != list[j].isCover {
					return list[i].isCover
				}
				return list[i].sort < list[j].sort
			})
			imagesByProd[pid] = list
		}

		variantsByProd := make(map[string][]collections.Record)
		for _, v := range variants {
			pid := asRelationID(v.Data["product"])
			if pid == "" {
				continue
			}
			variantsByProd[pid] = append(variantsByProd[pid], v)
		}
		for pid := range variantsByProd {
			list := variantsByProd[pid]
			sort.SliceStable(list, func(i, j int) bool {
				pi, pj := asFeedFloat(list[i].Data["price_override"]), asFeedFloat(list[j].Data["price_override"])
				if pi != pj {
					return pi < pj
				}
				return list[i].ID < list[j].ID
			})
			variantsByProd[pid] = list
		}

		publishedProducts := make([]collections.Record, 0, len(products))
		var stockIDs []string
		for _, p := range products {
			if status, ok := p.Data[contenttypes.StatusField].(string); ok && status != "" && status != contenttypes.StatusPublished {
				continue
			}
			publishedProducts = append(publishedProducts, p)
			if pvars := variantsByProd[p.ID]; len(pvars) > 0 {
				for _, v := range pvars {
					stockIDs = append(stockIDs, v.ID)
				}
			} else {
				stockIDs = append(stockIDs, p.ID)
			}
		}

		sort.SliceStable(publishedProducts, func(i, j int) bool {
			oi, oj := asFeedFloat(publishedProducts[i].Data["display_order"]), asFeedFloat(publishedProducts[j].Data["display_order"])
			if oi > 0 && oj > 0 && oi != oj {
				return oi < oj
			}
			if oi > 0 && oj <= 0 {
				return true
			}
			if oj > 0 && oi <= 0 {
				return false
			}
			si, sj := asFeedString(publishedProducts[i].Data["slug"]), asFeedString(publishedProducts[j].Data["slug"])
			if si != sj {
				return si < sj
			}
			return publishedProducts[i].ID < publishedProducts[j].ID
		})

		stockByID := make(map[string]int, len(stockIDs))
		const stockBatchSize = 200
		for start := 0; start < len(stockIDs); start += stockBatchSize {
			end := min(start+stockBatchSize, len(stockIDs))
			rows, stockErr := svc.StocksByVariantIDs(ctx, stockIDs[start:end])
			if stockErr != nil {
				return commerce.MerchantFeed{}, stockErr
			}
			for _, st := range rows {
				stockByID[st.VariantID] = st.Available
			}
		}

		var items []commerce.MerchantFeedItem
		for _, p := range publishedProducts {
			name := asFeedString(p.Data["name"])
			slug := asFeedString(p.Data["slug"])
			if name == "" || slug == "" {
				continue
			}
			productURL := resolveFeedProductURL(origin, pathTemplate, slug)
			if productURL == "" {
				continue
			}

			currencyRaw := firstNonEmpty(asFeedString(p.Data["currency"]), defaultCurrency)
			basePrice, priceErr := toPrice(p.Data["base_price"], currencyRaw)
			var basePriceCents int64
			if priceErr == nil {
				basePriceCents = basePrice.Cents
			}
			var compareAtCents int64
			if cmp, cmpErr := toPrice(p.Data["compare_at_price"], currencyRaw); cmpErr == nil && cmp.Cents > 0 {
				compareAtCents = cmp.Cents
			}

			coverURL := resolveFeedMediaURL(origin, asFeedString(p.Data["cover_image"]))
			var galleryURLs []string
			for _, g := range imagesByProd[p.ID] {
				if g.url != "" && g.url != coverURL {
					galleryURLs = append(galleryURLs, g.url)
				}
			}
			primaryImage := coverURL
			if primaryImage == "" && len(galleryURLs) > 0 {
				primaryImage = galleryURLs[0]
				galleryURLs = galleryURLs[1:]
			}

			desc := firstNonEmpty(asFeedString(p.Data["description"]), asFeedString(p.Data["seo_description"]), name)
			catName := catNames[asRelationID(p.Data["category"])]
			prodBrand := firstNonEmpty(asFeedString(p.Data["brand"]), brandName)
			prodGTIN := firstNonEmpty(asFeedString(p.Data["gtin"]), asFeedString(p.Data["barcode"]))
			prodMPN := asFeedString(p.Data["mpn"])
			prodWeight := asFeedString(p.Data["net_weight"])

			pvars := variantsByProd[p.ID]
			if len(pvars) == 0 {
				items = append(items, commerce.MerchantFeedItem{
					ID:                   firstNonEmpty(asFeedString(p.Data["sku"]), p.ID),
					Title:                name,
					Description:          desc,
					Link:                 productURL,
					ImageLink:            primaryImage,
					AdditionalImageLinks: galleryURLs,
					Available:            stockByID[p.ID],
					PriceCents:           basePriceCents,
					CompareAtCents:       compareAtCents,
					Currency:             currencyRaw,
					Brand:                prodBrand,
					GTIN:                 prodGTIN,
					MPN:                  prodMPN,
					ProductType:          catName,
					Size:                 prodWeight,
					Color:                asFeedString(p.Data["color"]),
				})
				continue
			}

			groupID := firstNonEmpty(asFeedString(p.Data["sku"]), p.ID)
			for _, v := range pvars {
				itemPriceCents := basePriceCents
				usedOverride := false
				if override, ok := v.Data["price_override"]; ok && override != nil {
					if vp, vpErr := toPrice(override, currencyRaw); vpErr == nil && vp.Cents > 0 {
						itemPriceCents = vp.Cents
						usedOverride = vp.Cents != basePriceCents
					}
				}
				itemCompareCents := int64(0)
				if !usedOverride && compareAtCents > itemPriceCents {
					itemCompareCents = compareAtCents
				}

				size := asFeedString(v.Data["size"])
				color := asFeedString(v.Data["color"])
				var optionParts []string
				if size != "" {
					optionParts = append(optionParts, size)
				}
				if color != "" && !strings.EqualFold(color, size) {
					optionParts = append(optionParts, color)
				}
				optionLabel := strings.Join(optionParts, " / ")
				itemTitle := name
				if optionLabel != "" {
					itemTitle = name + " - " + optionLabel
				}

				varImg := resolveFeedMediaURL(origin, asFeedString(v.Data["image"]))
				mainImg := firstNonEmpty(varImg, primaryImage)
				extraImgs := galleryURLs
				if varImg != "" && primaryImage != "" && varImg != primaryImage {
					extraImgs = append([]string{primaryImage}, galleryURLs...)
				}

				items = append(items, commerce.MerchantFeedItem{
					ID:                   firstNonEmpty(asFeedString(v.Data["sku"]), v.ID),
					ItemGroupID:          groupID,
					Title:                itemTitle,
					Description:          desc,
					Link:                 productURL,
					ImageLink:            mainImg,
					AdditionalImageLinks: extraImgs,
					Available:            stockByID[v.ID],
					PriceCents:           itemPriceCents,
					CompareAtCents:       itemCompareCents,
					Currency:             currencyRaw,
					Brand:                prodBrand,
					GTIN:                 firstNonEmpty(asFeedString(v.Data["gtin"]), asFeedString(v.Data["barcode"]), prodGTIN),
					MPN:                  firstNonEmpty(asFeedString(v.Data["mpn"]), prodMPN),
					ProductType:          catName,
					Size:                 firstNonEmpty(size, prodWeight),
					Color:                color,
				})
			}
		}

		return commerce.MerchantFeed{
			Title:       storeTitle,
			Link:        origin,
			Description: storeDesc,
			Items:       items,
		}, nil
	}
}

func (a *serveApp) resolveMerchantStoreMeta(ctx context.Context) (title, description, brand string) {
	var siteTitle, siteName, siteDesc, bizName string
	if a.modules["site"] && a.db != nil {
		pins := a.cfg.SiteSettingPins()
		if s, ok, err := resolveSiteSetting(ctx, pins, a.siteStore, a.db, "site.title"); err == nil && ok {
			siteTitle = strings.TrimSpace(s.Value)
		}
		if s, ok, err := resolveSiteSetting(ctx, pins, a.siteStore, a.db, "site.name"); err == nil && ok {
			siteName = strings.TrimSpace(s.Value)
		}
		if s, ok, err := resolveSiteSetting(ctx, pins, a.siteStore, a.db, "site.description"); err == nil && ok {
			siteDesc = strings.TrimSpace(s.Value)
		}
		if s, ok, err := resolveSiteSetting(ctx, pins, a.siteStore, a.db, "site.business_profile"); err == nil && ok && strings.TrimSpace(s.Value) != "" {
			var profile map[string]any
			if json.Unmarshal([]byte(s.Value), &profile) == nil {
				bizName = firstNonEmpty(asFeedString(profile["brand_name"]), asFeedString(profile["name"]))
			}
		}
	}

	var compBrand, compTagline string
	if rows, err := a.collectionService.ListRecords(ctx, "company_info", 1, 0); err == nil && len(rows) > 0 {
		compBrand = asFeedString(rows[0].Data["brand_name"])
		compTagline = asFeedString(rows[0].Data["tagline"])
	}

	brand = firstNonEmpty(compBrand, bizName, siteName, siteTitle)
	title = firstNonEmpty(siteTitle, brand, "Store")
	description = firstNonEmpty(siteDesc, compTagline, title)
	return title, description, brand
}

func (a *serveApp) resolveProductPathTemplate() string {
	for _, def := range a.getContentTypes() {
		if def.ID != "products" {
			continue
		}
		for _, act := range def.Actions {
			href := strings.TrimSpace(act.Href)
			if strings.Contains(href, "{slug}") {
				return href
			}
		}
	}
	return "/products/{slug}"
}

func listAllCollectionRecords(ctx context.Context, svc collections.Service, collectionID string) ([]collections.Record, error) {
	if svc.Repository == nil {
		return nil, nil
	}
	const pageSize = 100
	var all []collections.Record
	for offset := 0; offset <= collections.MaxListOffset; offset += pageSize {
		page, err := svc.ListRecords(ctx, collectionID, pageSize, offset)
		if errors.Is(err, collections.ErrCollectionNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < pageSize {
			break
		}
	}
	return all, nil
}

func resolveFeedMediaURL(origin, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return trimmed
	}
	if strings.HasPrefix(trimmed, "/") {
		if origin == "" {
			return trimmed
		}
		return origin + trimmed
	}
	path := "/media/" + url.PathEscape(trimmed)
	if origin == "" {
		return path
	}
	return origin + path
}

func resolveFeedProductURL(origin, template, slug string) string {
	cleanSlug := strings.Trim(strings.TrimSpace(slug), "/")
	if cleanSlug == "" {
		return ""
	}
	escaped := url.PathEscape(cleanSlug)
	path := strings.ReplaceAll(template, "{slug}", escaped)
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if origin == "" {
		return path
	}
	return origin + path
}

func asFeedString(val any) string {
	s, ok := val.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func asRelationID(val any) string {
	switch v := val.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		return asFeedString(v["id"])
	default:
		return ""
	}
}

func asFeedFloat(val any) float64 {
	switch v := val.(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	default:
		return 0
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
