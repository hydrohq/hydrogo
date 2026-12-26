package collections

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Semantic field format hints stored on collections.Field.
const (
	FormatEmail    = "email"
	FormatPhone    = "phone"
	FormatURL      = "url"
	FormatCurrency = "currency"
	FormatPercent  = "percent"
	FormatRating   = "rating"
)

// DefaultRatingMin and DefaultRatingMax apply to FormatRating when Min/Max are unset.
const (
	DefaultRatingMin = 0
	DefaultRatingMax = 5
)

var (
	currencyCodePattern = regexp.MustCompile(`^[A-Z]{3}$`)
	phoneFormatPattern  = regexp.MustCompile(`^\+?[0-9][0-9\s().-]{4,28}[0-9]$`)
)

func (s Schema) validateFieldFormat(field Field) error {
	if field.Format == "" {
		if field.Currency != "" || field.CurrencyField != "" {
			return fmt.Errorf("%w: currency options require format %q (field %q)", ErrInvalidSchema, FormatCurrency, field.ID)
		}
		return nil
	}
	switch field.Format {
	case FormatEmail, FormatPhone, FormatURL:
		if field.Kind != Text || field.Sequence != nil || field.Currency != "" || field.CurrencyField != "" {
			return fmt.Errorf("%w: format %q requires a plain text field (field %q)", ErrInvalidSchema, field.Format, field.ID)
		}
	case FormatCurrency:
		if field.Kind != Number {
			return fmt.Errorf("%w: format %q requires a number field (field %q)", ErrInvalidSchema, field.Format, field.ID)
		}
		if field.Currency != "" && !currencyCodePattern.MatchString(field.Currency) {
			return fmt.Errorf("%w: currency code must be 3 uppercase ISO letters (field %q)", ErrInvalidSchema, field.ID)
		}
		if field.CurrencyField != "" {
			if field.CurrencyField == field.ID {
				return fmt.Errorf("%w: currency_field cannot reference itself (field %q)", ErrInvalidSchema, field.ID)
			}
			ref, ok := s.fieldByID(field.CurrencyField)
			if !ok || (ref.Kind != Text && ref.Kind != Select) {
				return fmt.Errorf("%w: currency_field %q must reference a text or select field (field %q)", ErrInvalidSchema, field.CurrencyField, field.ID)
			}
		}
	case FormatPercent, FormatRating:
		if field.Kind != Number || field.Currency != "" || field.CurrencyField != "" {
			return fmt.Errorf("%w: format %q requires a number field without currency options (field %q)", ErrInvalidSchema, field.Format, field.ID)
		}
	default:
		return fmt.Errorf("%w: unknown field format %q (field %q)", ErrInvalidSchema, field.Format, field.ID)
	}
	return nil
}

func validateLineCellFormat(cell Field) error {
	if cell.Format == "" {
		if cell.Currency != "" || cell.CurrencyField != "" {
			return ErrInvalidSchema
		}
		return nil
	}
	if cell.CurrencyField != "" {
		return ErrInvalidSchema
	}
	switch cell.Format {
	case FormatEmail, FormatPhone, FormatURL:
		if cell.Kind != Text || cell.Currency != "" {
			return ErrInvalidSchema
		}
	case FormatCurrency:
		if cell.Kind != Number {
			return ErrInvalidSchema
		}
		if cell.Currency != "" && !currencyCodePattern.MatchString(cell.Currency) {
			return ErrInvalidSchema
		}
	case FormatPercent, FormatRating:
		if cell.Kind != Number || cell.Currency != "" {
			return ErrInvalidSchema
		}
	default:
		return ErrInvalidSchema
	}
	return nil
}

func validateFormattedValue(field Field, value any) error {
	if field.Format == "" {
		return nil
	}
	switch field.Format {
	case FormatEmail:
		text, ok := value.(string)
		if !ok || !isValidEmail(text) {
			return ErrInvalidRecord
		}
	case FormatPhone:
		text, ok := value.(string)
		if !ok || !isValidPhone(text) {
			return ErrInvalidRecord
		}
	case FormatURL:
		text, ok := value.(string)
		if !ok || !isValidURL(text) {
			return ErrInvalidRecord
		}
	case FormatRating:
		number, ok := numeric(value)
		if !ok {
			return ErrInvalidRecord
		}
		if field.Min == nil && number < DefaultRatingMin {
			return ErrInvalidRecord
		}
		if field.Max == nil && number > DefaultRatingMax {
			return ErrInvalidRecord
		}
	case FormatCurrency, FormatPercent:
		// Bounds and decimal precision are enforced in validateValue.
	default:
		return ErrInvalidRecord
	}
	return nil
}

func isValidEmail(raw string) bool {
	if len(raw) == 0 || len(raw) > 254 {
		return false
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	local, domain, ok := strings.Cut(raw, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") {
		return false
	}
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return false
	}
	if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return false
	}
	dot := strings.LastIndexByte(domain, '.')
	if dot <= 0 || len(domain)-dot-1 < 2 {
		return false
	}
	return true
}

func isValidPhone(raw string) bool {
	if len(raw) == 0 || len(raw) > 32 {
		return false
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed != raw || !phoneFormatPattern.MatchString(raw) {
		return false
	}
	digits := 0
	for i := 0; i < len(raw); i++ {
		if raw[i] >= '0' && raw[i] <= '9' {
			digits++
		}
	}
	return digits >= 6 && digits <= 15
}

func isValidURL(raw string) bool {
	if len(raw) == 0 || len(raw) > MaxFieldTextBytes {
		return false
	}
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	return parsed.Host != ""
}
