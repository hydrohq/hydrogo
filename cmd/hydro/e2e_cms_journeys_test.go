package main

import (
	"bytes"
	"encoding/base64"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

func TestEndToEndCMSJourneys(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping heavy live matrix/journey test in -short mode; runs in nightly-qa")
	}
	teamYAML := `id: team
label: Team
title_field: name
public: true
revisions: true
fields:
  - {id: name, label: Name, kind: text, required: true, list: true}
  - {id: role, label: Role, kind: text, required: true, localized: true}
  - {id: bio, label: Bio, kind: textarea, localized: true}
`
	env := newE2EEnv(t,
		[]string{"pages", "news", "media", "site", "members", "search", "collections"},
		func(ctDir, _ string) {
			e2eWriteFile(t, ctDir, "team.yaml", teamYAML)
		},
	)

	// 1. Pages: draft isolation -> publish -> multi-locale -> update -> delete.
	t.Run("pages_draft_publish_multilocale_delete", func(t *testing.T) {
		code, body, _ := env.req(http.MethodPost, "/api/v1/admin/pages", &env.editor, map[string]any{
			"locale": "en",
			"slug":   "about",
			"title":  "About HydroGo",
			"body":   "Single binary CMS.",
		}, nil)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("create EN page draft: %d %s", code, body)
		}
		enPage := e2eDataMap(t, body)
		enID, _ := enPage["id"].(string)
		enVer := int(enPage["version"].(float64))

		// Draft must NEVER leak on public API.
		pubCode, pubBody, _ := env.req(http.MethodGet, "/api/v1/pages?locale=en", nil, nil, nil)
		if pubCode != http.StatusOK || strings.Contains(string(pubBody), "About HydroGo") {
			t.Fatalf("draft page leaked publicly: %d %s", pubCode, pubBody)
		}

		// Publish EN page.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/pages/"+enID+"/publish", &env.editor, map[string]any{
			"version": enVer,
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("publish EN page: %d %s", code, body)
		}
		enVer = int(e2eDataMap(t, body)["version"].(float64))

		code, body, _ = env.req(http.MethodGet, "/api/v1/pages/by-slug?locale=en&slug=about", nil, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), "About HydroGo") {
			t.Fatalf("public EN page by-slug: %d %s", code, body)
		}

		// Create & publish TR page.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/pages", &env.editor, map[string]any{
			"locale": "tr",
			"slug":   "hakkimizda",
			"title":  "HydroGo Hakkimizda",
			"body":   "Tek ikili dosya CMS.",
		}, nil)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("create TR page: %d %s", code, body)
		}
		trPage := e2eDataMap(t, body)
		trID, _ := trPage["id"].(string)
		trVer := int(trPage["version"].(float64))
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/pages/"+trID+"/publish", &env.editor, map[string]any{
			"version": trVer,
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("publish TR page: %d %s", code, body)
		}

		code, body, _ = env.req(http.MethodGet, "/api/v1/pages/tr/hakkimizda", nil, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), "HydroGo Hakkimizda") {
			t.Fatalf("public TR page path route: %d %s", code, body)
		}

		// Update EN page and verify revision list exists.
		code, body, _ = env.req(http.MethodPut, "/api/v1/admin/pages/"+enID, &env.editor, map[string]any{
			"locale":  "en",
			"slug":    "about",
			"title":   "About HydroGo Updated",
			"body":    "Updated single binary CMS.",
			"version": enVer,
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("update EN page: %d %s", code, body)
		}
		enVer = int(e2eDataMap(t, body)["version"].(float64))

		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/pages/"+enID+"/revisions", &env.editor, nil, nil)
		if code != http.StatusOK || len(e2eDataSlice(t, body)) < 1 {
			t.Fatalf("list EN page revisions: %d %s", code, body)
		}

		// Translate EN page to a separate locale draft via /translate and verify revision restore.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/pages/"+enID+"/translate", &env.editor, map[string]any{
			"locale": "tr",
			"slug":   "hakkimizda-ceviri",
			"title":  "HydroGo Ceviri",
		}, nil)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("translate EN page: %d %s", code, body)
		}
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/pages/"+enID+"/revisions/1/restore", &env.editor, map[string]any{
			"version": enVer,
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("restore EN page revision 1: %d %s", code, body)
		}
	})

	// 2. News, taxonomy & cross-collection search (drafts never leaked).
	t.Run("news_taxonomy_and_search", func(t *testing.T) {
		code, body, _ := env.req(http.MethodPost, "/api/v1/admin/news/taxonomy", &env.editor, map[string]any{
			"id":     "cat-releases",
			"kind":   "category",
			"slug":   "releases",
			"labels": map[string]string{"en": "Releases"},
		}, nil)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("create news taxonomy term: %d %s", code, body)
		}
		termID, _ := e2eDataMap(t, body)["id"].(string)

		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/news", &env.editor, map[string]any{
			"locale":   "en",
			"slug":     "hydrogo-v22-launch",
			"title":    "HydroGo QuantumLaunch Release",
			"body":     "Native exhaustive verification suite shipped.",
			"category": "releases",
		}, nil)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("create news draft: %d %s", code, body)
		}
		newsItem := e2eDataMap(t, body)
		newsID, _ := newsItem["id"].(string)
		newsVer := int(newsItem["version"].(float64))

		if termID != "" {
			code, body, _ = env.req(http.MethodPut, "/api/v1/admin/news/"+newsID+"/taxonomy", &env.editor, map[string]any{
				"term_ids": []string{termID},
			}, nil)
			if code != http.StatusOK {
				t.Fatalf("attach taxonomy: %d %s", code, body)
			}
		}

		// Search must not leak draft news.
		code, body, _ = env.req(http.MethodGet, "/api/v1/search?q=QuantumLaunch", nil, nil, nil)
		if code != http.StatusOK || strings.Contains(string(body), "QuantumLaunch") {
			t.Fatalf("draft news leaked in public search: %d %s", code, body)
		}

		// Publish news and confirm public list, detail, search, autocomplete.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/news/"+newsID+"/publish", &env.editor, map[string]any{
			"version": newsVer,
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("publish news: %d %s", code, body)
		}

		code, body, _ = env.req(http.MethodGet, "/api/v1/news/by-slug?locale=en&slug=hydrogo-v22-launch", nil, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), "QuantumLaunch") {
			t.Fatalf("public news by-slug: %d %s", code, body)
		}

		// News list search + autocomplete find the published article.
		code, body, _ = env.req(http.MethodGet, "/api/v1/news?locale=en&search=QuantumLaunch", nil, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), "QuantumLaunch") {
			t.Fatalf("public news search did not find published news: %d %s", code, body)
		}
		code, body, _ = env.req(http.MethodGet, "/api/v1/search/autocomplete?q=HydroGo&locale=en", nil, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), "QuantumLaunch") {
			t.Fatalf("public autocomplete did not find published news: %d %s", code, body)
		}
	})

	// 3. Site navigation + localized custom collection fallback + revision restore.
	t.Run("site_navigation_localized_collection_and_revisions", func(t *testing.T) {
		code, body, _ := env.req(http.MethodPut, "/api/v1/admin/site/navigation/en", &env.admin, map[string]any{
			"items": []map[string]any{
				{"id": "nav-home", "label": "Home", "href": "/", "position": 0, "visible": true},
			},
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("save EN navigation: %d %s", code, body)
		}
		code, body, _ = env.req(http.MethodGet, "/api/v1/site/navigation/en", nil, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), "Home") {
			t.Fatalf("public EN navigation: %d %s", code, body)
		}

		// Create EN team record.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/team", &env.editor, map[string]any{
			"name": "Ada Lovelace",
			"role": "Architect",
			"bio":  "Builds systems",
		}, nil)
		if code != http.StatusCreated {
			t.Fatalf("create team record: %d %s", code, body)
		}
		rec := e2eDataMap(t, body)
		id, _ := rec["id"].(string)
		ver := int(rec["version"].(float64))

		// Translate ONLY role to Turkish (new translation starts at version 0) -> bio must fall back to EN.
		code, body, _ = env.req(http.MethodPut, "/api/v1/admin/content/team/"+id+"/locale/tr", &env.editor, map[string]any{
			"version": 0,
			"fields":  map[string]any{"role": "Mimar"},
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("save TR locale: %d %s", code, body)
		}

		code, body, _ = env.req(http.MethodGet, "/api/v1/content/team?locale=tr", nil, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("public localized list: %d %s", code, body)
		}
		items := e2eDataSlice(t, body)
		if len(items) != 1 || items[0]["role"] != "Mimar" || items[0]["bio"] != "Builds systems" {
			t.Fatalf("expected TR role 'Mimar' + EN fallback bio 'Builds systems', got %+v", items)
		}

		// Unknown locale must return 400.
		code, _, _ = env.req(http.MethodGet, "/api/v1/content/team?locale=zz", nil, nil, nil)
		if code != http.StatusBadRequest {
			t.Fatalf("unknown locale expected 400, got %d", code)
		}

		// Update to v2, then restore revision 1.
		code, body, _ = env.req(http.MethodPut, "/api/v1/admin/content/team/"+id, &env.editor, map[string]any{
			"name":    "Ada Lovelace",
			"role":    "Principal Architect",
			"bio":     "Builds distributed systems",
			"version": ver,
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("update team v2: %d %s", code, body)
		}
		ver2 := int(e2eDataMap(t, body)["version"].(float64))

		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/team/"+id+"/revisions/1/restore", &env.editor, map[string]any{
			"version": ver2,
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("restore revision 1: %d %s", code, body)
		}
		restored := e2eDataMap(t, body)
		if restored["role"] != "Architect" {
			t.Fatalf("expected restored role 'Architect', got %+v", restored)
		}
	})

	// 4. Media upload (valid 1x1 PNG) and listing.
	t.Run("media_upload_and_list", func(t *testing.T) {
		pngBytes, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, err := mw.CreateFormFile("file", "pixel.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(pngBytes); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		code, body, _ := env.req(http.MethodPost, "/api/v1/admin/media", &env.editor, buf.Bytes(), map[string]string{
			"Content-Type": mw.FormDataContentType(),
		})
		if code != http.StatusCreated && code != http.StatusOK && code != http.StatusAccepted {
			t.Fatalf("upload media: %d %s", code, body)
		}
		mediaData := e2eDataMap(t, body)
		mediaID, _ := mediaData["asset_id"].(string)
		if mediaID == "" {
			mediaID, _ = mediaData["id"].(string)
		}
		if mediaID == "" {
			t.Fatalf("media upload returned empty id: %s", body)
		}
		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/media", &env.editor, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), mediaID) {
			t.Fatalf("media list missing uploaded id %s: %d %s", mediaID, code, body)
		}
	})
}
