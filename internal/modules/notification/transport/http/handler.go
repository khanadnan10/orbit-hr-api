package notificationhttp

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

type Handler struct {
	devices *notification.DeviceService
}

func NewHandler(devices *notification.DeviceService) *Handler {
	return &Handler{devices: devices}
}

func (h *Handler) RegisterDevice(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		Platform string `json:"platform"`
		FCMToken string `json:"fcm_token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	dev, err := h.devices.Register(r.Context(), tc, req.Platform, req.FCMToken)
	if err != nil {
		if errors.Is(err, notification.ErrValidation) {
			httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to register device.")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"device": dev})
}

func (h *Handler) UnregisterDevice(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		FCMToken string `json:"fcm_token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.devices.Unregister(r.Context(), tc, req.FCMToken); err != nil {
		if errors.Is(err, notification.ErrValidation) {
			httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to unregister device.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_JSON", "Malformed or invalid JSON request body.")
		return false
	}
	return true
}
