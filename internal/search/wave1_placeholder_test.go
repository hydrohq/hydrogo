package search

import (
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
)

func TestAdminSearchLikeTermsRespectStartIndexOnPostgres(t *testing.T) {
	h := AdminSearchHandler{Dialect: database.Postgres}
	conds, args := h.likeTerms("title", "alpha beta", 3)
	if len(conds) != 2 || len(args) != 2 {
		t.Fatalf("got %d conds, %d args", len(conds), len(args))
	}
	if conds[0] != "LOWER(title) LIKE $3 ESCAPE '!'" {
		t.Fatalf("conds[0] = %q, want $3", conds[0])
	}
	if conds[1] != "LOWER(title) LIKE $4 ESCAPE '!'" {
		t.Fatalf("conds[1] = %q, want $4", conds[1])
	}
}
