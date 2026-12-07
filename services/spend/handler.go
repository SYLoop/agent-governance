package spend

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	contract "github.com/yansigit/agent-governance/contracts/spend"
	"github.com/yansigit/agent-governance/observability"
)

// Handler is the JSON API a later control-plane gateway can mount.
// It does not authenticate callers. Wire it behind the admin API.
func Handler(svc *Service) http.Handler {
	h := &httpHandler{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/usage", h.ingest)
	mux.HandleFunc("POST /v1/budgets", h.createBudget)
	mux.HandleFunc("GET /v1/budgets", h.listBudgets)
	mux.HandleFunc("GET /v1/budgets/{id}", h.getBudget)
	mux.HandleFunc("PATCH /v1/budgets/{id}", h.updateBudget)
	mux.HandleFunc("POST /v1/decisions", h.decide)
	mux.HandleFunc("GET /v1/rollups", h.rollups)
	mux.HandleFunc("POST /v1/overrides", h.override)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	return observability.Wrap("spend", mux)
}

type httpHandler struct {
	svc *Service
}

func (h *httpHandler) ingest(w http.ResponseWriter, r *http.Request) {
	var ev contract.UsageEvent
	if err := decode(r, &ev); err != nil {
		writeErr(w, err)
		return
	}
	got, err := h.svc.Ingest(r.Context(), ev)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (h *httpHandler) createBudget(w http.ResponseWriter, r *http.Request) {
	var in NewBudget
	if err := decode(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	got, err := h.svc.CreateBudget(r.Context(), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, got)
}

func (h *httpHandler) listBudgets(w http.ResponseWriter, r *http.Request) {
	got, err := h.svc.ListBudgets(r.Context(), r.URL.Query().Get("tenant_id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (h *httpHandler) getBudget(w http.ResponseWriter, r *http.Request) {
	got, err := h.svc.GetBudget(r.Context(), r.URL.Query().Get("tenant_id"), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (h *httpHandler) updateBudget(w http.ResponseWriter, r *http.Request) {
	var in BudgetPatch
	if err := decode(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	got, err := h.svc.UpdateBudget(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (h *httpHandler) decide(w http.ResponseWriter, r *http.Request) {
	var q contract.DecisionQuery
	if err := decode(r, &q); err != nil {
		writeErr(w, err)
		return
	}
	got, err := h.svc.Decide(r.Context(), q)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (h *httpHandler) rollups(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, err := time.Parse(time.RFC3339, q.Get("from"))
	if err != nil {
		writeErr(w, errors.Join(ErrValidation, err))
		return
	}
	to, err := time.Parse(time.RFC3339, q.Get("to"))
	if err != nil {
		writeErr(w, errors.Join(ErrValidation, err))
		return
	}
	got, err := h.svc.Rollup(r.Context(), RollupQuery{
		TenantID: q.Get("tenant_id"),
		Group:    q.Get("group"),
		From:     from,
		To:       to,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (h *httpHandler) override(w http.ResponseWriter, r *http.Request) {
	var in NewOverride
	if err := decode(r, &in); err != nil {
		writeErr(w, err)
		return
	}
	got, err := h.svc.GrantOverride(r.Context(), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, got)
}

func decode(r *http.Request, dest any) error {
	defer func() { _ = r.Body.Close() }()
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dest); err != nil {
		return errors.Join(ErrValidation, err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	var ve *contract.ValidationError
	switch {
	case errors.As(err, &ve):
		status = http.StatusBadRequest
	case errors.Is(err, ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, ErrUnpriced):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrValidation):
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
