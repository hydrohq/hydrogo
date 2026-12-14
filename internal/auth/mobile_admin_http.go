package auth

import (
	"net/http"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
)

func (h HTTPHandler) listAccountDevices(w http.ResponseWriter, r *http.Request) {
	noStoreAuthResponse(w)
	user := UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusUnauthorized, "Authentication is required.", nil)
		return
	}
	mobileSvc := h.Service.MobileService()
	if mobileSvc == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "Mobile session service is unavailable.", nil)
		return
	}
	currentDeviceID := ""
	if p := PrincipalFromContext(r.Context()); p.Kind == PrincipalMobile {
		currentDeviceID = p.TokenID
	}
	devices, err := mobileSvc.ListDeviceSessions(r.Context(), user.ID, currentDeviceID)
	if err != nil {
		api.WriteInternalError(w, r, "could not list mobile devices", err)
		return
	}
	if devices == nil {
		devices = []DeviceSessionSummary{}
	}
	api.WriteData(w, http.StatusOK, map[string]any{"devices": devices}, nil)
}

func (h HTTPHandler) revokeAccountDevice(w http.ResponseWriter, r *http.Request) {
	noStoreAuthResponse(w)
	user := UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusUnauthorized, "Authentication is required.", nil)
		return
	}
	mobileSvc := h.Service.MobileService()
	if mobileSvc == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "Mobile session service is unavailable.", nil)
		return
	}
	deviceID := strings.TrimSpace(r.PathValue("deviceId"))
	if deviceID == "" {
		api.WriteError(w, r, http.StatusBadRequest, "deviceId is required.", nil)
		return
	}
	if err := mobileSvc.RevokeDevice(r.Context(), user.ID, deviceID); err != nil {
		api.WriteInternalError(w, r, "could not revoke mobile device", err)
		return
	}
	h.recordAuthEvent(r, "mobile_auth.device_revoked", user.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (h HTTPHandler) revokeAllAccountDevices(w http.ResponseWriter, r *http.Request) {
	noStoreAuthResponse(w)
	user := UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusUnauthorized, "Authentication is required.", nil)
		return
	}
	mobileSvc := h.Service.MobileService()
	if mobileSvc == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "Mobile session service is unavailable.", nil)
		return
	}
	if err := mobileSvc.RevokeAllDevices(r.Context(), user.ID); err != nil {
		api.WriteInternalError(w, r, "could not revoke mobile devices", err)
		return
	}
	h.recordAuthEvent(r, "mobile_auth.all_devices_revoked", user.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (h HTTPHandler) listUserDevices(w http.ResponseWriter, r *http.Request) {
	noStoreAuthResponse(w)
	if !h.adminUserManage(r) {
		api.WriteError(w, r, http.StatusForbidden, "Insufficient permissions.", nil)
		return
	}
	mobileSvc := h.Service.MobileService()
	if mobileSvc == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "Mobile session service is unavailable.", nil)
		return
	}
	userID := strings.TrimSpace(r.PathValue("id"))
	if userID == "" {
		api.WriteError(w, r, http.StatusBadRequest, "user id is required.", nil)
		return
	}
	devices, err := mobileSvc.ListDeviceSessions(r.Context(), userID, "")
	if err != nil {
		api.WriteInternalError(w, r, "could not list user devices", err)
		return
	}
	if devices == nil {
		devices = []DeviceSessionSummary{}
	}
	api.WriteData(w, http.StatusOK, map[string]any{"devices": devices}, nil)
}

func (h HTTPHandler) revokeUserDevice(w http.ResponseWriter, r *http.Request) {
	noStoreAuthResponse(w)
	if !h.adminUserManage(r) {
		api.WriteError(w, r, http.StatusForbidden, "Insufficient permissions.", nil)
		return
	}
	mobileSvc := h.Service.MobileService()
	if mobileSvc == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "Mobile session service is unavailable.", nil)
		return
	}
	userID := strings.TrimSpace(r.PathValue("id"))
	deviceID := strings.TrimSpace(r.PathValue("deviceId"))
	if userID == "" || deviceID == "" {
		api.WriteError(w, r, http.StatusBadRequest, "user id and deviceId are required.", nil)
		return
	}
	if err := mobileSvc.RevokeDevice(r.Context(), userID, deviceID); err != nil {
		api.WriteInternalError(w, r, "could not revoke user device", err)
		return
	}
	h.recordAuthEvent(r, "mobile_auth.admin_device_revoked", userID+":"+deviceID)
	w.WriteHeader(http.StatusNoContent)
}
