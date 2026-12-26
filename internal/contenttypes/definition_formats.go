package contenttypes

import (
	"fmt"
	"regexp"

	"github.com/hydrohq/hydrogo/internal/collections"
)

var currencyCodeRE = regexp.MustCompile(`^[A-Z]{3}$`)

func (d Definition) validateFieldFormat(field Field) error {
	if field.Format == "" {
		if field.Currency != "" || field.CurrencyField != "" {
			return fmt.Errorf("%w: currency options require format %q (field %q)", ErrInvalidDefinition, collections.FormatCurrency, field.ID)
		}
		return nil
	}
	switch field.Format {
	case collections.FormatEmail, collections.FormatPhone, collections.FormatURL:
		if field.Kind != "text" || field.Sequence != nil || field.Widget != "" || field.Currency != "" || field.CurrencyField != "" {
			return fmt.Errorf("%w: format %q requires a plain text field without widget or sequence (field %q)", ErrInvalidDefinition, field.Format, field.ID)
		}
	case collections.FormatCurrency:
		if field.Kind != "number" {
			return fmt.Errorf("%w: format %q requires a number field (field %q)", ErrInvalidDefinition, field.Format, field.ID)
		}
		if field.Currency != "" && !currencyCodeRE.MatchString(field.Currency) {
			return fmt.Errorf("%w: field %q currency must be 3 uppercase ISO letters", ErrInvalidDefinition, field.ID)
		}
		if field.CurrencyField != "" {
			if field.CurrencyField == field.ID {
				return fmt.Errorf("%w: field %q currency_field cannot reference itself", ErrInvalidDefinition, field.ID)
			}
			ref, ok := d.fieldByID(field.CurrencyField)
			if !ok || (ref.Kind != "text" && ref.Kind != "select") {
				return fmt.Errorf("%w: field %q currency_field %q must reference a text or select field", ErrInvalidDefinition, field.ID, field.CurrencyField)
			}
		}
	case collections.FormatPercent, collections.FormatRating:
		if field.Kind != "number" || field.Currency != "" || field.CurrencyField != "" {
			return fmt.Errorf("%w: format %q requires a number field without currency options (field %q)", ErrInvalidDefinition, field.Format, field.ID)
		}
	default:
		return fmt.Errorf("%w: field %q has unknown format %q", ErrInvalidDefinition, field.ID, field.Format)
	}
	return nil
}

func validateLineCellFormat(cell Field) error {
	if cell.Format == "" {
		if cell.Currency != "" || cell.CurrencyField != "" {
			return fmt.Errorf("nested field %q: currency options require format %q", cell.ID, collections.FormatCurrency)
		}
		return nil
	}
	if cell.CurrencyField != "" {
		return fmt.Errorf("nested field %q: currency_field is not supported on line cells", cell.ID)
	}
	switch cell.Format {
	case collections.FormatEmail, collections.FormatPhone, collections.FormatURL:
		if cell.Kind != "text" || cell.Currency != "" {
			return fmt.Errorf("nested field %q: format %q requires a text field", cell.ID, cell.Format)
		}
	case collections.FormatCurrency:
		if cell.Kind != "number" {
			return fmt.Errorf("nested field %q: format %q requires a number field", cell.ID, cell.Format)
		}
		if cell.Currency != "" && !currencyCodeRE.MatchString(cell.Currency) {
			return fmt.Errorf("nested field %q: currency must be 3 uppercase ISO letters", cell.ID)
		}
	case collections.FormatPercent, collections.FormatRating:
		if cell.Kind != "number" || cell.Currency != "" {
			return fmt.Errorf("nested field %q: format %q requires a number field", cell.ID, cell.Format)
		}
	default:
		return fmt.Errorf("nested field %q has unknown format %q", cell.ID, cell.Format)
	}
	return nil
}
