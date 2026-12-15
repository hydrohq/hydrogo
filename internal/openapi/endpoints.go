package openapi

func addMobileAndPushPaths(paths, schemas map[string]any) {
	schemas["MobileTokenPair"] = map[string]any{
		"type":     "object",
		"required": []string{"access_token", "refresh_token", "token_type", "expires_in", "expires_at"},
		"properties": map[string]any{
			"access_token":  map[string]any{"type": "string"},
			"refresh_token": map[string]any{"type": "string"},
			"token_type":    map[string]any{"type": "string", "enum": []any{"Bearer"}},
			"expires_in":    map[string]any{"type": "integer"},
			"expires_at":    map[string]any{"type": "string", "format": "date-time"},
		},
	}
	schemas["MobileLoginRequest"] = map[string]any{
		"type":     "object",
		"required": []string{"email", "password", "device_id", "platform"},
		"properties": map[string]any{
			"email":       map[string]any{"type": "string", "format": "email"},
			"password":    map[string]any{"type": "string", "format": "password"},
			"mfa_code":    map[string]any{"type": "string"},
			"device_id":   map[string]any{"type": "string"},
			"device_name": map[string]any{"type": "string"},
			"platform":    map[string]any{"type": "string"},
		},
	}
	schemas["MobileRefreshRequest"] = map[string]any{
		"type":       "object",
		"required":   []string{"refresh_token"},
		"properties": map[string]any{"refresh_token": map[string]any{"type": "string"}},
	}
	schemas["MobileRevokeRequest"] = map[string]any{
		"type":       "object",
		"required":   []string{"device_id"},
		"properties": map[string]any{"device_id": map[string]any{"type": "string"}},
	}
	schemas["MobileDevice"] = map[string]any{
		"type":     "object",
		"required": []string{"device_id", "device_name", "platform", "created_at", "last_used_at", "is_current"},
		"properties": map[string]any{
			"device_id":    map[string]any{"type": "string"},
			"device_name":  map[string]any{"type": "string"},
			"platform":     map[string]any{"type": "string"},
			"created_at":   map[string]any{"type": "string", "format": "date-time"},
			"last_used_at": map[string]any{"type": "string", "format": "date-time"},
			"is_current":   map[string]any{"type": "boolean"},
		},
	}
	schemas["MobileDeviceList"] = map[string]any{
		"type":     "object",
		"required": []string{"devices"},
		"properties": map[string]any{
			"devices": map[string]any{"type": "array", "items": jsonRef("MobileDevice")},
		},
	}
	schemas["PushDeviceRegistration"] = map[string]any{
		"type":     "object",
		"required": []string{"platform", "token"},
		"properties": map[string]any{
			"platform":    map[string]any{"type": "string", "enum": []any{"fcm", "apns", "webpush"}},
			"token":       map[string]any{"type": "string"},
			"device_name": map[string]any{"type": "string"},
			"keys":        map[string]any{"type": "object", "additionalProperties": true},
		},
	}
	schemas["PushDevice"] = map[string]any{
		"type":     "object",
		"required": []string{"id", "principal_type", "principal_id", "platform", "last_seen_at", "created_at"},
		"properties": map[string]any{
			"id":             map[string]any{"type": "string"},
			"tenant_id":      map[string]any{"type": "string"},
			"principal_type": map[string]any{"type": "string"},
			"principal_id":   map[string]any{"type": "string"},
			"platform":       map[string]any{"type": "string"},
			"token":          map[string]any{"type": "string"},
			"device_name":    map[string]any{"type": "string"},
			"last_seen_at":   map[string]any{"type": "string", "format": "date-time"},
			"created_at":     map[string]any{"type": "string", "format": "date-time"},
		},
	}
	schemas["PushDeviceEnvelope"] = map[string]any{
		"type":     "object",
		"required": []string{"data"},
		"properties": map[string]any{
			"data": map[string]any{
				"type":     "object",
				"required": []string{"device"},
				"properties": map[string]any{
					"device": jsonRef("PushDevice"),
				},
			},
		},
	}
	schemas["PushDeviceList"] = map[string]any{
		"type":     "object",
		"required": []string{"data"},
		"properties": map[string]any{
			"data": map[string]any{
				"type":     "object",
				"required": []string{"devices"},
				"properties": map[string]any{
					"devices": map[string]any{"type": "array", "items": jsonRef("PushDevice")},
				},
			},
		},
	}

	loginOp := func(opID, path string) map[string]any {
		return map[string]any{
			"post": map[string]any{
				"operationId": opID,
				"requestBody": map[string]any{"required": true, "content": jsonContent(jsonRef("MobileLoginRequest"))},
				"responses": map[string]any{
					"200": okResponse("Bearer token pair", jsonRef("MobileTokenPair")),
					"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
					"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
					"429": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
				},
			},
		}
	}
	paths["/api/v1/auth/mobile/login"] = loginOp("staffMobileCompatibilityLogin", "/api/v1/auth/mobile/login")
	paths["/api/v1/mobile/auth/login"] = loginOp("staffMobileLogin", "/api/v1/mobile/auth/login")
	refreshOp := func(opID string) map[string]any {
		return map[string]any{
			"post": map[string]any{
				"operationId": opID,
				"requestBody": map[string]any{"required": true, "content": jsonContent(jsonRef("MobileRefreshRequest"))},
				"responses": map[string]any{
					"200": okResponse("Rotated bearer token pair", jsonRef("MobileTokenPair")),
					"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
					"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
				},
			},
		}
	}
	paths["/api/v1/auth/mobile/refresh"] = refreshOp("staffMobileCompatibilityRefresh")
	paths["/api/v1/mobile/auth/refresh"] = refreshOp("staffMobileRefresh")
	paths["/api/v1/auth/mobile/logout"] = map[string]any{
		"post": map[string]any{
			"operationId": "staffMobileCompatibilityLogout",
			"parameters":  []any{headerParam("Authorization")},
			"requestBody": map[string]any{"required": false, "content": jsonContent(jsonRef("MobileRevokeRequest"))},
			"responses": map[string]any{
				"204": map[string]any{"description": "Staff mobile device session revoked."},
				"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
			},
		},
	}
	for _, base := range []string{"/api/v1/mobile/auth", "/api/v1/auth/mobile"} {
		_ = base
	}
	paths["/api/v1/mobile/auth/devices"] = map[string]any{
		"get": map[string]any{
			"operationId": "listStaffMobileDevices",
			"parameters":  []any{headerParam("Authorization")},
			"responses": map[string]any{
				"200": okResponse("Active device sessions", jsonRef("MobileDeviceList")),
				"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
			},
		},
	}
	paths["/api/v1/mobile/auth/revoke"] = map[string]any{
		"post": map[string]any{
			"operationId": "revokeStaffMobileDevice",
			"parameters":  []any{headerParam("Authorization")},
			"requestBody": map[string]any{"required": true, "content": jsonContent(jsonRef("MobileRevokeRequest"))},
			"responses": map[string]any{
				"204": map[string]any{"description": "Device sessions revoked."},
				"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
				"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
			},
		},
	}
	paths["/api/v1/mobile/auth/revoke-all"] = map[string]any{
		"post": map[string]any{
			"operationId": "revokeAllStaffMobileDevices",
			"parameters":  []any{headerParam("Authorization")},
			"responses": map[string]any{
				"204": map[string]any{"description": "All staff mobile sessions revoked."},
				"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
			},
		},
	}
	paths["/api/v1/push/devices"] = map[string]any{
		"get": map[string]any{
			"operationId": "listPushDevices",
			"parameters":  []any{headerParam("Authorization")},
			"responses": map[string]any{
				"200": okResponse("Registered push devices", jsonRef("PushDeviceList")),
				"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
			},
		},
		"post": map[string]any{
			"operationId": "registerPushDevice",
			"parameters":  []any{headerParam("Authorization")},
			"requestBody": map[string]any{"required": true, "content": jsonContent(jsonRef("PushDeviceRegistration"))},
			"responses": map[string]any{
				"200": okResponse("Registered push device", jsonRef("PushDeviceEnvelope")),
				"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
				"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
			},
		},
	}
	paths["/api/v1/push/devices/{id}"] = map[string]any{
		"delete": map[string]any{
			"operationId": "unregisterPushDevice",
			"parameters":  []any{pathParam("id"), headerParam("Authorization")},
			"responses": map[string]any{
				"204": map[string]any{"description": "Push device unregistered."},
				"404": map[string]any{"$ref": "#/components/responses/NotFound"},
			},
		},
	}
	paths["/api/v1/push/config"] = map[string]any{
		"get": map[string]any{
			"operationId": "getPushConfig",
			"responses": map[string]any{
				"200": okResponse("Push public key", map[string]any{
					"type": "object", "properties": map[string]any{"public_key": map[string]any{"type": "string"}},
				}),
			},
		},
	}
}

func addAdminV015Paths(paths, schemas map[string]any) {
	jsonObject := map[string]any{"type": "object", "additionalProperties": true}
	envelope := func(desc string) map[string]any {
		return okResponse(desc, map[string]any{
			"type": "object", "required": []string{"data"},
			"properties": map[string]any{"data": jsonObject},
		})
	}
	addOp := func(path, method, opID string, params []any, body string, responses map[string]any) {
		item, _ := paths[path].(map[string]any)
		if item == nil {
			item = map[string]any{}
			paths[path] = item
		}
		op := map[string]any{
			"operationId": opID,
			"parameters":  params,
			"responses":   responses,
		}
		if body != "" {
			op["requestBody"] = map[string]any{"required": true, "content": jsonContent(jsonRef(body))}
		}
		item[method] = op
	}
	auth := []any{headerParam("Authorization")}
	adminRead := func(path, opID string) {
		addOp(path, "get", opID, auth, "", map[string]any{"200": envelope("Response"), "401": map[string]any{"$ref": "#/components/responses/Unauthorized"}, "403": map[string]any{"$ref": "#/components/responses/Forbidden"}})
	}
	adminWrite := func(path, method, opID, body string) {
		addOp(path, method, opID, auth, body, map[string]any{"200": envelope("Response"), "400": map[string]any{"$ref": "#/components/responses/InvalidRequest"}, "401": map[string]any{"$ref": "#/components/responses/Unauthorized"}, "403": map[string]any{"$ref": "#/components/responses/Forbidden"}})
	}
	idParam := pathParam("id")

	// Approvals
	adminRead("/api/v1/admin/approvals", "listApprovals")
	adminRead("/api/v1/admin/approvals/{id}", "getApproval")
	adminWrite("/api/v1/admin/approvals/{id}/approve", "post", "approveApproval", "")
	adminWrite("/api/v1/admin/approvals/{id}/reject", "post", "rejectApproval", "")
	// Dashboards
	adminRead("/api/v1/admin/dashboards", "listDashboards")
	adminRead("/api/v1/admin/dashboards/{id}", "getDashboard")
	adminRead("/api/v1/admin/dashboard", "getAdminDashboard")
	// Ledger
	adminRead("/api/v1/admin/ledger/accounts", "listLedgerAccounts")
	adminWrite("/api/v1/admin/ledger/accounts", "post", "createLedgerAccount", "")
	adminWrite("/api/v1/admin/ledger/journals", "post", "postLedgerJournal", "")
	adminRead("/api/v1/admin/ledger/journals/{id}", "getLedgerJournal")
	adminWrite("/api/v1/admin/ledger/journals/{id}/reverse", "post", "reverseLedgerJournal", "")
	adminRead("/api/v1/admin/ledger/accounts/{id}/balance", "getLedgerAccountBalance")
	adminRead("/api/v1/admin/ledger/accounts/{id}/statement", "getLedgerAccountStatement")
	adminRead("/api/v1/admin/ledger/reconcile", "reconcileLedger")
	// Commerce
	adminRead("/api/v1/admin/commerce/orders", "listCommerceOrders")
	adminRead("/api/v1/admin/commerce/orders/{id}", "getCommerceOrder")
	adminWrite("/api/v1/admin/commerce/orders/{id}/refund", "post", "refundCommerceOrder", "")
	adminWrite("/api/v1/admin/commerce/orders/{id}/cancel", "post", "cancelCommerceOrder", "")
	adminRead("/api/v1/admin/commerce/refunds-required", "listRefundsRequired")
	adminRead("/api/v1/admin/commerce/refunds-required/count", "countRefundsRequired")
	adminWrite("/api/v1/admin/commerce/refunds-required/{id}/resolve", "post", "resolveRefundRequired", "")
	adminRead("/api/v1/admin/commerce/stock", "listCommerceStock")
	adminWrite("/api/v1/admin/commerce/stock", "post", "setCommerceStock", "")
	adminWrite("/api/v1/admin/commerce/stock/adjust", "post", "adjustCommerceStock", "")
	adminRead("/api/v1/admin/commerce/stock/low", "listLowStock")
	adminRead("/api/v1/admin/commerce/stock/{id}/movements", "listStockMovements")
	adminRead("/api/v1/admin/commerce/discount-codes", "listDiscountCodes")
	adminWrite("/api/v1/admin/commerce/discount-codes", "post", "createDiscountCode", "")
	adminWrite("/api/v1/admin/commerce/discount-codes/{id}/active", "post", "setDiscountCodeActive", "")
	adminRead("/api/v1/admin/commerce/shipping/carriers", "listShippingCarriers")
	adminRead("/api/v1/admin/commerce/invoicing/status", "getInvoicingStatus")
	adminWrite("/api/v1/admin/commerce/orders/{id}/shipment/offers", "post", "listShipmentOffers", "")
	adminWrite("/api/v1/admin/commerce/orders/{id}/shipment", "post", "createShipment", "")
	adminWrite("/api/v1/admin/commerce/orders/{id}/shipment/cancel", "post", "cancelShipment", "")
	adminWrite("/api/v1/admin/commerce/orders/{id}/invoice", "post", "issueOrderInvoice", "")
	// Forms
	adminRead("/api/v1/admin/site/forms", "listForms")
	adminWrite("/api/v1/admin/site/forms", "post", "createForm", "")
	adminRead("/api/v1/admin/site/forms/{id}", "getForm")
	adminWrite("/api/v1/admin/site/forms/{id}", "put", "updateForm", "")
	addOp("/api/v1/admin/site/forms/{id}", "delete", "deleteForm", auth, "", map[string]any{"204": map[string]any{"description": "Deleted"}, "404": map[string]any{"$ref": "#/components/responses/NotFound"}})
	// Workflows
	adminRead("/api/v1/admin/workflows", "listWorkflows")
	adminRead("/api/v1/admin/workflows/runs", "listWorkflowRuns")
	adminRead("/api/v1/admin/workflows/runs/{id}", "getWorkflowRun")
	adminWrite("/api/v1/admin/workflows/{id}/trigger", "post", "triggerWorkflow", "")
	adminWrite("/api/v1/admin/workflows/runs/{id}/replay", "post", "replayWorkflowRun", "")
	// Content type admin API
	adminRead("/api/v1/admin/content-types", "listContentTypes")
	adminWrite("/api/v1/admin/content-types", "post", "createContentType", "")
	adminWrite("/api/v1/admin/content-types/{id}", "put", "updateContentType", "")
	addOp("/api/v1/admin/content-types/{id}", "delete", "deleteContentType", append(auth, idParam), "", map[string]any{"204": map[string]any{"description": "Deleted"}})
	// Content admin API
	adminRead("/api/v1/admin/content/{type}", "adminListContent")
	adminWrite("/api/v1/admin/content/{type}", "post", "adminCreateContent", "")
	adminRead("/api/v1/admin/content/{type}/{id}", "adminGetContent")
	adminWrite("/api/v1/admin/content/{type}/{id}", "put", "adminUpdateContent", "")
	addOp("/api/v1/admin/content/{type}/{id}", "delete", "adminDeleteContent", append(auth, pathParam("type"), pathParam("id")), "", map[string]any{"204": map[string]any{"description": "Deleted"}})
	adminWrite("/api/v1/admin/content/_batch", "post", "adminBatchContent", "BatchRequest")
	addOp("/api/v1/admin/content/_batch", "post", "adminBatchContent", auth, "BatchRequest", nil)
	// fix overwritten responses for batch
	paths["/api/v1/admin/content/_batch"].(map[string]any)["post"].(map[string]any)["responses"] = map[string]any{"200": envelope("Batch result"), "400": map[string]any{"$ref": "#/components/responses/InvalidRequest"}}
	adminRead("/api/v1/admin/content/{type}/aggregate", "adminAggregateContent")
	adminRead("/api/v1/admin/content/{type}/{id}/related", "adminRelatedContent")
	adminRead("/api/v1/admin/content/{type}/{id}/activity", "adminContentActivity")
	adminRead("/api/v1/admin/content/{type}/{id}/revisions", "adminContentRevisions")
	adminRead("/api/v1/admin/content/{type}/{id}/print", "adminPrintContent")
}
