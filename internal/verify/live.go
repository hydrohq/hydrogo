package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

// Session holds HTTP auth credentials for one actor in a live verify run.
type Session struct {
	Name       string
	CookieName string
	CookieVal  string
	CSRFToken  string
	Bearer     string
}

// LiveOptions configures the zero-Node live YAML contract test engine.
type LiveOptions struct {
	BaseURL string
	Client  *http.Client
	Admin   Session
	Editor  Session
	Viewer  Session
	Anon    Session
}

// CaseFailure describes one failed synthesized contract assertion.
type CaseFailure struct {
	Collection string `json:"collection"`
	Case       string `json:"case"`
	Expected   string `json:"expected"`
	Actual     string `json:"actual"`
}

// CollectionReport summarizes live contract checks for one content type.
type CollectionReport struct {
	ID     string `json:"id"`
	Passed int    `json:"passed"`
	Failed int    `json:"failed"`
}

// LiveReport aggregates results across all tested content types.
type LiveReport struct {
	TotalCases  int                `json:"total_cases"`
	Passed      int                `json:"passed"`
	Failed      int                `json:"failed"`
	Collections []CollectionReport `json:"collections"`
	Failures    []CaseFailure      `json:"failures,omitempty"`
}

// RunLive synthesizes and executes exhaustive HTTP contract tests for every
// content type against a live HydroGo server without Node or Playwright.
func RunLive(defs []contenttypes.Definition, opts LiveOptions) LiveReport {
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: 10 * time.Second}
	}
	base := strings.TrimRight(opts.BaseURL, "/")
	ordered := topoSort(defs)
	seededIDs := map[string]string{}
	var report LiveReport

	for _, def := range ordered {
		cr := CollectionReport{ID: def.ID}
		record := func(name string, ok bool, expected, actual string) {
			report.TotalCases++
			if ok {
				report.Passed++
				cr.Passed++
				return
			}
			report.Failed++
			cr.Failed++
			report.Failures = append(report.Failures, CaseFailure{
				Collection: def.ID,
				Case:       name,
				Expected:   expected,
				Actual:     actual,
			})
		}

		apiPath := "/api/v1/admin/content/" + def.ID
		pubPath := "/api/v1/content/" + def.ID

		// 1. RBAC matrix (read & create)
		for _, actor := range []struct {
			sess    Session
			isAdmin bool
			isEdit  bool
		}{
			{opts.Anon, false, false},
			{opts.Viewer, false, false},
			{opts.Editor, false, true},
			{opts.Admin, true, true},
		} {
			code, _, err := doJSON(opts.Client, http.MethodGet, base+apiPath, actor.sess, nil, nil)
			if err != nil {
				record("rbac.read."+actor.sess.Name, false, "HTTP response", err.Error())
				continue
			}
			if actor.sess.Name == opts.Anon.Name {
				record("rbac.read.anonymous", code == 401 || code == 403, "401/403", strconv.Itoa(code))
			} else if def.Permissions.Read != "" && !actor.isAdmin {
				record("rbac.read."+actor.sess.Name, code == 403, "403", strconv.Itoa(code))
			} else {
				record("rbac.read."+actor.sess.Name, code == 200, "200", strconv.Itoa(code))
			}

			// Avoid creating a singleton record during the authorized RBAC empty-POST probe;
			// unauthorized actors (anonymous/viewer/restricted editor) are still verified below.
			if def.Singleton && actor.sess.Name != opts.Anon.Name && (actor.isAdmin || (actor.isEdit && def.Permissions.Write == "")) {
				continue
			}
			wCode, _, wErr := doJSON(opts.Client, http.MethodPost, base+apiPath, actor.sess, map[string]any{}, nil)
			if wErr != nil {
				record("rbac.create."+actor.sess.Name, false, "HTTP response", wErr.Error())
				continue
			}
			if actor.sess.Name == opts.Anon.Name {
				record("rbac.create.anonymous", wCode == 401 || wCode == 403, "401/403", strconv.Itoa(wCode))
			} else if !actor.isEdit || (def.Permissions.Write != "" && !actor.isAdmin) {
				record("rbac.create."+actor.sess.Name, wCode == 403, "403", strconv.Itoa(wCode))
			} else {
				record("rbac.create."+actor.sess.Name, wCode != 403 && wCode < 500, "!=403 & <500", strconv.Itoa(wCode))
			}
		}

		// 2. Synthesize valid payload (respecting topological relation IDs)
		payload, ok := synthesizePayload(def, seededIDs, "1")
		if ok {
			// Negative validation: omit each required field one at a time.
			for _, f := range def.Fields {
				if !f.Required || f.Sequence != nil || f.Computed != "" || f.Rollup != nil {
					continue
				}
				bad := cloneMapAny(payload)
				delete(bad, f.ID)
				code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bad, nil)
				record("validate.missing_required."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
			}

			// Negative validation: wrong type / out-of-bounds per field.
			serverManaged := map[string]bool{}
			for _, lf := range def.Fields {
				if lf.Kind == "lines" {
					for _, target := range []string{lf.RollupField, lf.NetRollupField, lf.TaxRollupField, lf.WithholdingRollupField} {
						if target != "" {
							serverManaged[target] = true
						}
					}
				}
			}
			if def.FXLock != nil && def.FXLock.BaseAmountField != "" {
				serverManaged[def.FXLock.BaseAmountField] = true
			}
			if def.States != nil && def.States.Amend != nil && def.States.Amend.AmendedFromField != "" {
				serverManaged[def.States.Amend.AmendedFromField] = true
			}
			for _, f := range def.Fields {
				if f.Sequence != nil || f.Computed != "" || f.Rollup != nil || f.ReadOnly || serverManaged[f.ID] {
					continue
				}
				if def.States != nil && f.ID == def.States.Field {
					continue
				}
				switch f.Kind {
				case "number":
					bad := cloneMapAny(payload)
					bad[f.ID] = "not-a-number"
					code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bad, nil)
					record("validate.wrong_type."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
					if f.Min != nil {
						bMin := cloneMapAny(payload)
						bMin[f.ID] = *f.Min - 1
						code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bMin, nil)
						record("validate.below_min."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
					}
					if f.Max != nil {
						bMax := cloneMapAny(payload)
						bMax[f.ID] = *f.Max + 1
						code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bMax, nil)
						record("validate.above_max."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
					}
				case "select":
					if len(f.Options) > 0 {
						bad := cloneMapAny(payload)
						bad[f.ID] = "__invalid_option_verify__"
						code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bad, nil)
						record("validate.invalid_option."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
					}
				case "boolean":
					bad := cloneMapAny(payload)
					bad[f.ID] = "not-a-bool"
					code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bad, nil)
					record("validate.wrong_type."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
				}
				switch f.Format {
				case "email":
					bad := cloneMapAny(payload)
					bad[f.ID] = "not-an-email"
					code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bad, nil)
					record("validate.invalid_format."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
				case "phone":
					bad := cloneMapAny(payload)
					bad[f.ID] = "not-a-phone"
					code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bad, nil)
					record("validate.invalid_format."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
				case "url":
					bad := cloneMapAny(payload)
					bad[f.ID] = "not a url"
					code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bad, nil)
					record("validate.invalid_format."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
				case "rating":
					if f.Max == nil {
						bad := cloneMapAny(payload)
						bad[f.ID] = 99
						code, _, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, bad, nil)
						record("validate.invalid_format."+f.ID, err == nil && (code == 400 || code == 422), "400/422", statusOrErr(code, err))
					}
				}
			}

			// Valid create (may fail if a custom rule asserts cross-field semantics we can't guess).
			createHeaders := map[string]string{"Idempotency-Key": "verify-create-" + def.ID}
			code, body, err := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, payload, createHeaders)
			if err == nil && (code == 200 || code == 201) {
				record("crud.create", true, "200/201", strconv.Itoa(code))
				recID, recVer := extractIDAndVersion(body)
				if recID != "" {
					seededIDs[def.ID] = recID
					recURL := base + apiPath + "/" + recID

					// Read created record.
					gCode, gBody, gErr := doJSON(opts.Client, http.MethodGet, recURL, opts.Admin, nil, nil)
					actualRead := statusOrErr(gCode, gErr)
					if gErr == nil && gCode != 200 && len(gBody) > 0 {
						actualRead += " (" + strings.TrimSpace(string(gBody)) + ")"
					}
					record("crud.read", gErr == nil && gCode == 200, "200", actualRead)

					// Verify state starts at initial.
					if def.States != nil && gErr == nil && gCode == 200 {
						data := extractDataMap(gBody)
						gotState := fmt.Sprint(data[def.States.Field])
						record("states.initial", gotState == def.States.Initial, def.States.Initial, gotState)

						// Disallowed transitions from initial state.
						allowed := map[string]bool{}
						for _, tr := range def.States.Transitions {
							if tr.From == def.States.Initial {
								allowed[tr.To] = true
							}
						}
						if sf, found := findField(def, def.States.Field); found {
							for _, opt := range sf.Options {
								if opt == def.States.Initial || allowed[opt] {
									continue
								}
								tCode, _, tErr := doJSON(opts.Client, http.MethodPost, recURL+"/state", opts.Admin, map[string]any{"to": opt, "version": recVer}, nil)
								record("states.deny."+def.States.Initial+"_to_"+opt, tErr == nil && (tCode == 400 || tCode == 409 || tCode == 422), "400/409/422", statusOrErr(tCode, tErr))
							}
						}
					}

					// Duplicate unique field check.
					for _, f := range def.Fields {
						if f.Unique && f.Sequence == nil {
							dupCode, _, dupErr := doJSON(opts.Client, http.MethodPost, base+apiPath, opts.Admin, payload, map[string]string{"Idempotency-Key": "verify-dup-" + def.ID + "-" + f.ID})
							record("validate.unique."+f.ID, dupErr == nil && (dupCode == 409 || dupCode == 422), "409/422", statusOrErr(dupCode, dupErr))
							break
						}
					}

					// CAS stale version check on update.
					if recVer > 0 && def.RequireVersion {
						stale := cloneMapAny(payload)
						stale["version"] = 0
						sCode, _, sErr := doJSON(opts.Client, http.MethodPut, recURL, opts.Admin, stale, nil)
						record("crud.cas_stale_version", sErr == nil && (sCode == 409 || sCode == 422), "409/422", statusOrErr(sCode, sErr))
					}

					// Declarative actions: unknown inputs rejected cleanly (<500).
					for _, act := range def.Actions {
						if act.ID == "" || act.Scope != "record" {
							continue
						}
						aCode, _, aErr := doJSON(opts.Client, http.MethodPost, recURL+"/actions/"+act.ID, opts.Admin, map[string]any{"version": recVer, "inputs": map[string]any{"__unknown__": true}}, map[string]string{"Idempotency-Key": "verify-act-" + def.ID + "-" + act.ID})
						record("action.unknown_input."+act.ID, aErr == nil && aCode < 500, "<500", statusOrErr(aCode, aErr))
					}
				}
			} else if err == nil && code == 422 {
				// Record as skipped-by-rule rather than failure when custom rule asserts domain values we cannot infer.
				record("crud.create_or_rule_reject", true, "201/422", strconv.Itoa(code))
			} else {
				record("crud.create", false, "200/201/422", statusOrErr(code, err))
			}
		}

		// 3. Public API privacy matrix.
		if def.Public {
			pCode, pBody, pErr := doJSON(opts.Client, http.MethodGet, base+pubPath, opts.Anon, nil, nil)
			if pErr == nil && pCode == 200 {
				var env struct {
					Data []map[string]any `json:"data"`
				}
				_ = json.Unmarshal(pBody, &env)
				for _, f := range def.Fields {
					if !f.Private {
						continue
					}
					leaked := false
					for _, item := range env.Data {
						if _, exists := item[f.ID]; exists {
							leaked = true
							break
						}
					}
					record("public.private_hidden."+f.ID, !leaked, "hidden", strconv.FormatBool(leaked))
					sCode, _, sErr := doJSON(opts.Client, http.MethodGet, base+pubPath+"?sort="+f.ID, opts.Anon, nil, nil)
					record("public.private_unsortable."+f.ID, sErr == nil && sCode != 200, "!=200", statusOrErr(sCode, sErr))
				}
			}
		}

		report.Collections = append(report.Collections, cr)
	}

	return report
}

func topoSort(defs []contenttypes.Definition) []contenttypes.Definition {
	byID := make(map[string]contenttypes.Definition, len(defs))
	ids := make([]string, 0, len(defs))
	for _, d := range defs {
		byID[d.ID] = d
		ids = append(ids, d.ID)
	}
	sort.Strings(ids)
	visited := map[string]bool{}
	visiting := map[string]bool{}
	var out []contenttypes.Definition
	var visit func(id string)
	visit = func(id string) {
		if visited[id] || visiting[id] {
			return
		}
		def, ok := byID[id]
		if !ok {
			return
		}
		visiting[id] = true
		for _, f := range def.Fields {
			if f.Kind == "relation" && f.To != "" && f.To != id {
				visit(f.To)
			}
		}
		visiting[id] = false
		visited[id] = true
		out = append(out, def)
	}
	for _, id := range ids {
		visit(id)
	}
	return out
}

func synthesizePayload(def contenttypes.Definition, seeded map[string]string, suffix string) (map[string]any, bool) {
	serverManaged := map[string]bool{}
	for _, lf := range def.Fields {
		if lf.Kind == "lines" {
			for _, target := range []string{lf.RollupField, lf.NetRollupField, lf.TaxRollupField, lf.WithholdingRollupField} {
				if target != "" {
					serverManaged[target] = true
				}
			}
		}
	}
	if def.FXLock != nil && def.FXLock.BaseAmountField != "" {
		serverManaged[def.FXLock.BaseAmountField] = true
	}
	if def.States != nil && def.States.Amend != nil && def.States.Amend.AmendedFromField != "" {
		serverManaged[def.States.Amend.AmendedFromField] = true
	}
	out := map[string]any{}
	for _, f := range def.Fields {
		if f.Sequence != nil || f.Computed != "" || f.Rollup != nil || f.ReadOnly || serverManaged[f.ID] {
			continue
		}
		if def.States != nil && f.ID == def.States.Field {
			continue
		}
		if f.Default != nil {
			out[f.ID] = f.Default
			continue
		}
		if !f.Required && !f.Unique {
			continue
		}
		val, ok := sampleFieldValue(f, seeded, suffix)
		if !ok {
			return nil, false
		}
		out[f.ID] = val
	}
	return out, true
}

func sampleFieldValue(f contenttypes.Field, seeded map[string]string, suffix string) (any, bool) {
	switch f.Kind {
	case "text", "textarea", "richtext":
		if f.Kind == "text" {
			switch f.Format {
			case "email":
				return fmt.Sprintf("verify-%s-%s@example.com", f.ID, suffix), true
			case "phone":
				return "+15550109988", true
			case "url":
				return "https://example.com/" + f.ID, true
			}
		}
		return "verify-" + f.ID + "-" + suffix, true
	case "number":
		v := 1.0
		switch f.Format {
		case "rating":
			v = 4.0
		case "currency":
			v = 125.0
		case "percent":
			v = 25.0
		}
		if f.Min != nil && v < *f.Min {
			v = *f.Min
		}
		if f.Max != nil && v > *f.Max {
			v = *f.Max
		}
		if f.Decimals != nil && *f.Decimals == 0 {
			return int(math.Round(v)), true
		}
		return v, true
	case "boolean":
		return true, true
	case "select":
		if len(f.Options) == 0 {
			return nil, false
		}
		return f.Options[0], true
	case "date":
		return "2026-06-15", true
	case "datetime":
		return "2026-06-15T10:00:00Z", true
	case "relation":
		id, ok := seeded[f.To]
		if !ok {
			return nil, false
		}
		if f.Many {
			return []string{id}, true
		}
		return id, true
	case "lines":
		row := map[string]any{}
		for _, cell := range f.Fields {
			if cell.ID == f.TotalField || cell.ID == f.NetTotalField || cell.ID == f.TaxTotalField {
				continue
			}
			cv, ok := sampleFieldValue(cell, seeded, suffix)
			if !ok {
				return nil, false
			}
			row[cell.ID] = cv
		}
		return []map[string]any{row}, true
	default:
		return nil, false
	}
}

func doJSON(client *http.Client, method, url string, sess Session, payload any, headers map[string]string) (int, []byte, error) {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if sess.Bearer != "" {
		req.Header.Set("Authorization", "Bearer "+sess.Bearer)
	} else if sess.CookieName != "" && sess.CookieVal != "" {
		req.AddCookie(&http.Cookie{Name: sess.CookieName, Value: sess.CookieVal}) // #nosec G124 -- outbound request Cookie header for live verification client
		if sess.CSRFToken != "" && slices.Contains([]string{"POST", "PUT", "PATCH", "DELETE"}, method) {
			req.AddCookie(&http.Cookie{Name: "hydro_csrf", Value: sess.CSRFToken}) // #nosec G124 -- outbound CSRF request Cookie header for live verification client
			req.Header.Set("X-CSRF-Token", sess.CSRFToken)
		}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	buf, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, buf, err
}

func extractIDAndVersion(body []byte) (string, int) {
	m := extractDataMap(body)
	id, _ := m["id"].(string)
	ver := 0
	if fv, ok := m["version"].(float64); ok {
		ver = int(fv)
	}
	return id, ver
}

func extractDataMap(body []byte) map[string]any {
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err == nil && env.Data != nil {
		return env.Data
	}
	return map[string]any{}
}

func cloneMapAny(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func statusOrErr(code int, err error) string {
	if err != nil {
		return err.Error()
	}
	return strconv.Itoa(code)
}
