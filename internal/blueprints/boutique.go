package blueprints

import (
	"context"
	"fmt"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

// BoutiqueDefinitions returns the standard open-source boutique e-commerce
// content types (store settings, catalog, variants, gallery, and orders).
func BoutiqueDefinitions() []contenttypes.Definition {
	return []contenttypes.Definition{
		{
			ID:          "store_settings",
			Label:       "Store Settings",
			Description: "Boutique store identity, color palette, typography and quick-order settings.",
			Group:       "Advanced",
			Icon:        "palette",
			TitleField:  "brand_name",
			Public:      true,
			Singleton:   true,
			Fields: []contenttypes.Field{
				{ID: "brand_name", Label: "Brand Name", Kind: "text", Required: true, List: true},
				{ID: "slogan", Label: "Slogan", Kind: "text"},
				{ID: "logo_url", Label: "Logo URL", Kind: "text"},
				{ID: "hero_image", Label: "Hero Banner Image", Kind: "text"},
				{ID: "primary_color", Label: "Primary Accent Color (Hex)", Kind: "text"},
				{ID: "background_color", Label: "Background Color (Hex)", Kind: "text"},
				{ID: "font_preset", Label: "Typography Preset", Kind: "select", Options: []string{"editorial_serif", "modern_sans", "v0_geist"}},
				{ID: "layout_mode", Label: "Layout Mode", Kind: "select", Options: []string{"multipage", "onepage"}},
				{ID: "card_style", Label: "Product Card Style", Kind: "select", Options: []string{"editorial", "minimal", "bordered"}},
				{ID: "hero_style", Label: "Hero Style", Kind: "select", Options: []string{"split", "fullbleed", "minimal"}},
				{ID: "whatsapp_phone", Label: "WhatsApp Order Phone", Kind: "text", Required: true},
				{ID: "instagram_handle", Label: "Instagram Handle", Kind: "text"},
				{ID: "announcement_text", Label: "Top Announcement Bar", Kind: "text"},
				{ID: "free_shipping_min", Label: "Free Shipping Threshold", Kind: "number", Min: floatPtr(0)},
				{ID: "currency", Label: "Currency", Kind: "text"},
				{ID: "about_story", Label: "About Us Story", Kind: "textarea"},
				{ID: "return_policy", Label: "Return & Exchange Policy", Kind: "textarea"},
				{ID: "shipping_policy", Label: "Shipping Policy", Kind: "textarea"},
				{ID: "privacy_policy", Label: "Privacy Policy", Kind: "textarea"},
				{ID: "distance_sales", Label: "Distance Sales Agreement", Kind: "textarea"},
				{ID: "promo_code", Label: "Active Promo Code", Kind: "text"},
				{ID: "promo_discount", Label: "Promo Discount (%)", Kind: "number", Min: floatPtr(0), Max: floatPtr(90)},
				{ID: "store_address", Label: "Store Address", Kind: "textarea"},
				{ID: "store_hours", Label: "Opening Hours", Kind: "text"},
				{ID: "contact_email", Label: "Contact Email", Kind: "text"},
				{ID: "seo_title", Label: "SEO Title", Kind: "text"},
				{ID: "seo_description", Label: "SEO Description", Kind: "textarea"},
				// Cross-compatibility fields with boutique_settings
				{ID: "store_name", Label: "Store Name (Alias)", Kind: "text"},
				{ID: "tagline", Label: "Tagline (Alias)", Kind: "text"},
				{ID: "whatsapp_number", Label: "WhatsApp (Alias)", Kind: "text"},
				{ID: "theme_color", Label: "Theme Color (Alias)", Kind: "text"},
				{ID: "hero_title", Label: "Hero Title (Alias)", Kind: "text"},
				{ID: "hero_subtitle", Label: "Hero Subtitle (Alias)", Kind: "text"},
				{ID: "shipping_info", Label: "Shipping Info (Alias)", Kind: "text"},
				{ID: "instagram_url", Label: "Instagram URL (Alias)", Kind: "text"},
			},
		},
		{
			ID:          "products",
			Label:       "Products",
			Description: "Boutique product catalog, prices, variants and stock status.",
			Group:       "Advanced",
			Icon:        "shopping-bag",
			TitleField:  "title",
			Public:      true,
			Drafts:      true,
			Fields: []contenttypes.Field{
				{ID: "title", Label: "Product Title", Kind: "text", Required: true, List: true, Searchable: true},
				{ID: "slug", Label: "URL Slug", Kind: "text", Required: true, Unique: true, List: true, Filterable: true},
				{ID: "category", Label: "Category", Kind: "text", List: true, Filterable: true},
				{ID: "price", Label: "Price", Kind: "number", Decimals: intPtr(2), Min: floatPtr(0), Required: true, List: true, Filterable: true},
				{ID: "compare_at_price", Label: "Compare-at Price", Kind: "number", Decimals: intPtr(2), Min: floatPtr(0), List: true},
				{ID: "description", Label: "Description", Kind: "richtext", Searchable: true},
				{ID: "image_url", Label: "Main Image URL", Kind: "text"},
				{ID: "secondary_image_url", Label: "Hover Image URL", Kind: "text"},
				{ID: "gallery_json", Label: "Gallery Images JSON", Kind: "textarea"},
				{ID: "variants_json", Label: "Variants JSON", Kind: "textarea"},
				{ID: "badge", Label: "Badge", Kind: "text", List: true},
				{ID: "is_featured", Label: "Featured on Homepage", Kind: "boolean", List: true, Filterable: true},
				{ID: "in_stock", Label: "In Stock", Kind: "boolean", List: true, Filterable: true},
				{ID: "sizes", Label: "Sizes (Legacy)", Kind: "text"},
				{ID: "stock", Label: "Stock Quantity", Kind: "number", Min: floatPtr(0)},
			},
		},
		{
			ID:          "orders",
			Label:       "Orders",
			Description: "Customer orders placed through the storefront.",
			Group:       "Advanced",
			Icon:        "package",
			TitleField:  "order_code",
			Public:      false,
			Fields: []contenttypes.Field{
				{ID: "order_code", Label: "Order Code", Kind: "text", Required: true, List: true, Searchable: true},
				{ID: "customer_name", Label: "Customer Name", Kind: "text", Required: true, List: true, Searchable: true},
				{ID: "customer_phone", Label: "Customer Phone", Kind: "text", Required: true, List: true},
				{ID: "customer_address", Label: "Delivery Address", Kind: "textarea", Required: true},
				{ID: "items_json", Label: "Order Items", Kind: "textarea", Required: true},
				{ID: "total_price", Label: "Total Amount", Kind: "number", Decimals: intPtr(2), Min: floatPtr(0), Required: true, List: true},
				{ID: "status", Label: "Status", Kind: "select", Options: []string{"PENDING_WHATSAPP", "new", "confirmed", "shipped", "completed", "cancelled"}, List: true, Filterable: true},
				// Cross-compatibility fields with boutique_orders
				{ID: "order_no", Label: "Order No.", Kind: "text"},
				{ID: "shipping_address", Label: "Address", Kind: "textarea"},
				{ID: "items_summary", Label: "Items", Kind: "textarea"},
				{ID: "total_amount", Label: "Amount", Kind: "number"},
				{ID: "order_channel", Label: "Channel", Kind: "text"},
			},
		},
		{
			ID:          "categories",
			Label:       "Categories",
			Description: "Storefront product categories.",
			Group:       "Advanced",
			Icon:        "folder",
			TitleField:  "name",
			Public:      true,
			Fields: []contenttypes.Field{
				{ID: "name", Label: "Category Name", Kind: "text", Required: true, List: true, Searchable: true},
				{ID: "slug", Label: "URL Slug", Kind: "text", Required: true, Unique: true, List: true, Filterable: true},
				{ID: "description", Label: "Description", Kind: "textarea", Searchable: true},
			},
		},
		{
			ID:          "variants",
			Label:       "Variants",
			Description: "Size/color/option combinations per product linked to atomic commerce stock.",
			Group:       "Advanced",
			Icon:        "layers",
			TitleField:  "sku",
			Public:      true,
			Fields: []contenttypes.Field{
				{ID: "product", Label: "Product", Kind: "relation", To: "products", Required: true, List: true, Filterable: true},
				{ID: "sku", Label: "SKU", Kind: "text", Required: true, Unique: true, List: true, Searchable: true},
				{ID: "size", Label: "Size", Kind: "text", List: true, Filterable: true},
				{ID: "color", Label: "Color", Kind: "text", List: true, Filterable: true},
				{ID: "price_override", Label: "Price Override", Kind: "number", Decimals: intPtr(2), Min: floatPtr(0)},
				{ID: "image", Label: "Variant Image", Kind: "media"},
			},
		},
		{
			ID:          "product_images",
			Label:       "Product Gallery",
			Description: "Additional photos per product.",
			Group:       "Advanced",
			Icon:        "image",
			TitleField:  "alt",
			Public:      true,
			Fields: []contenttypes.Field{
				{ID: "product", Label: "Product", Kind: "relation", To: "products", Required: true, List: true, Filterable: true},
				{ID: "image", Label: "Image", Kind: "media", Required: true},
				{ID: "alt", Label: "Alt Text", Kind: "text"},
				{ID: "sort_order", Label: "Sort Order", Kind: "number", Min: floatPtr(0)},
			},
		},
	}
}

// EnsureBoutiqueSchemas creates or updates the boutique collections for the given tenant scope.
func EnsureBoutiqueSchemas(ctx context.Context, colSvc collections.Service, scope tenant.Scope) error {
	defs := BoutiqueDefinitions()
	schemas, err := contenttypes.Schemas(defs)
	if err != nil {
		return fmt.Errorf("compile boutique schemas: %w", err)
	}

	tenantCtx := tenant.WithScope(ctx, scope)
	if err := colSvc.SyncSchemas(tenantCtx, schemas); err != nil {
		return fmt.Errorf("sync boutique collections: %w", err)
	}
	return nil
}

func intPtr(i int) *int {
	return &i
}

func floatPtr(f float64) *float64 {
	return &f
}
