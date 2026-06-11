package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/AmirDezyani/xui-seller/internal/settings"
)

type planPayload struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Days           int    `json:"days"`
	GB             int    `json:"gb"`
	DeviceLimit    int    `json:"device_limit"`
	PriceMicroUSDT int64  `json:"price_micro_usdt"`
	SortOrder      int    `json:"sort_order"`
	Enabled        bool   `json:"enabled"`
}

func planFromStore(p *settings.Plan) planPayload {
	return planPayload{
		ID: p.ID, Name: p.Name, Days: p.Days, GB: p.GB,
		DeviceLimit: p.DeviceLimit, PriceMicroUSDT: p.PriceMicroUSDT,
		SortOrder: p.SortOrder, Enabled: p.Enabled,
	}
}

type planUpsertRequest struct {
	Name           string `json:"name"`
	Days           int    `json:"days"`
	GB             int    `json:"gb"`
	DeviceLimit    int    `json:"device_limit"`
	PriceMicroUSDT int64  `json:"price_micro_usdt"`
	SortOrder      int    `json:"sort_order"`
	Enabled        bool   `json:"enabled"`
}

func (r *planUpsertRequest) validate() string {
	switch {
	case r.Name == "":
		return "name is required"
	case r.Days < 0 || r.GB < 0 || r.DeviceLimit < 0:
		return "days, gb and device_limit must be >= 0"
	case r.PriceMicroUSDT <= 0:
		return "price_micro_usdt must be > 0"
	}
	return ""
}

func (r *planUpsertRequest) toInput() settings.PlanInput {
	return settings.PlanInput{
		Name: r.Name, Days: r.Days, GB: r.GB, DeviceLimit: r.DeviceLimit,
		PriceMicroUSDT: r.PriceMicroUSDT, SortOrder: r.SortOrder, Enabled: r.Enabled,
	}
}

func (s *Server) handleListPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.deps.Settings.ListAllPlans(r.Context())
	if err != nil {
		slog.Error("list plans", "err", err)
		writeErr(w, http.StatusInternalServerError, "list plans failed")
		return
	}
	out := make([]planPayload, 0, len(plans))
	for i := range plans {
		out = append(out, planFromStore(&plans[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	var req planUpsertRequest
	if !readJSON(w, r, &req) {
		return
	}
	if msg := req.validate(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	p, err := s.deps.Settings.CreatePlan(r.Context(), req.toInput())
	if err != nil {
		slog.Error("create plan", "err", err)
		writeErr(w, http.StatusInternalServerError, "create plan failed")
		return
	}
	writeJSON(w, http.StatusCreated, planFromStore(p))
}

func (s *Server) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req planUpsertRequest
	if !readJSON(w, r, &req) {
		return
	}
	if msg := req.validate(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	p, err := s.deps.Settings.UpdatePlan(r.Context(), id, req.toInput())
	switch {
	case errors.Is(err, settings.ErrNotFound):
		writeErr(w, http.StatusNotFound, "plan not found")
		return
	case err != nil:
		slog.Error("update plan", "err", err)
		writeErr(w, http.StatusInternalServerError, "update plan failed")
		return
	}
	writeJSON(w, http.StatusOK, planFromStore(p))
}

func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	switch err := s.deps.Settings.DeletePlan(r.Context(), id); {
	case errors.Is(err, settings.ErrInUse):
		writeErr(w, http.StatusConflict, "plan has orders; disable it instead of deleting")
	case errors.Is(err, settings.ErrNotFound):
		writeErr(w, http.StatusNotFound, "plan not found")
	case err != nil:
		slog.Error("delete plan", "err", err)
		writeErr(w, http.StatusInternalServerError, "delete plan failed")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
