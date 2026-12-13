package contenttypes

import "testing"

func TestRetentionAndPIIMetadataValidation(t *testing.T) {
	t.Parallel()

	valid := Definition{
		ID:             "patients",
		Label:          "Patients",
		RetentionDays:  365,
		LegalHold:      false,
		LegalHoldField: "legal_hold",
		Fields: []Field{
			{ID: "full_name", Label: "Full Name", Kind: "text", Required: true, PII: true},
			{ID: "email", Label: "Email", Kind: "text", PII: true},
			{ID: "legal_hold", Label: "Legal Hold", Kind: "boolean"},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid retention/PII definition, got: %v", err)
	}

	negRetention := valid
	negRetention.RetentionDays = -1
	if err := negRetention.Validate(); err == nil {
		t.Fatal("expected negative retention_days to fail validation")
	}

	missingHoldField := valid
	missingHoldField.LegalHoldField = "nonexistent"
	if err := missingHoldField.Validate(); err == nil {
		t.Fatal("expected unknown legal_hold_field to fail validation")
	}

	wrongTypeHoldField := valid
	wrongTypeHoldField.LegalHoldField = "full_name"
	if err := wrongTypeHoldField.Validate(); err == nil {
		t.Fatal("expected non-boolean legal_hold_field to fail validation")
	}
}
