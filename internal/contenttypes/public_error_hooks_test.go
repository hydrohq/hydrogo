package contenttypes

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/collections"
)

func TestWriteServiceErrorSurfacesPublicStatusErrorAndSanitizesUnknown(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/content/faq", nil)

	rec := httptest.NewRecorder()
	writeServiceError(rec, req, hydrogo.Unprocessable("validation failed by hook", map[string]string{"question": "blocked"}), collections.Schema{})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload["message"] != "validation failed by hook" {
		t.Fatalf("message = %v", payload["message"])
	}

	recUnknown := httptest.NewRecorder()
	writeServiceError(recUnknown, req, errors.New("internal sqlite error"), collections.Schema{})
	if recUnknown.Code != http.StatusInternalServerError || strings.Contains(recUnknown.Body.String(), "sqlite") {
		t.Fatalf("unknown error leaked or wrong status: code=%d body=%s", recUnknown.Code, recUnknown.Body.String())
	}
}
