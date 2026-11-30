package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jb-private/ecommerce-api/internal/auth"
	"github.com/jb-private/ecommerce-api/internal/commerce"
	"github.com/jb-private/ecommerce-api/internal/store/postgres"
)

type connectionResponse struct {
	ID         uuid.UUID `json:"id"`
	Provider   string    `json:"provider"`
	ShopDomain string    `json:"shop_domain"`
	Status     string    `json:"status"`
}

func connectionDTO(c commerce.Connection) connectionResponse {
	return connectionResponse{c.ID, c.Provider, c.ShopDomain, c.Status}
}

func connectionRoutes(router chi.Router, verifier *auth.Verifier, repo *postgres.ConnectionRepository) {
	router.Route("/v1/connections", func(r chi.Router) {
		r.Use(verifier.Middleware)
		r.Get("/", func(w http.ResponseWriter, req *http.Request) {
			tenant, ok := requestTenant(w, req)
			if !ok {
				return
			}
			connections, err := repo.List(req.Context(), tenant)
			if err != nil {
				connectionError(w, req, err)
				return
			}
			data := make([]connectionResponse, 0, len(connections))
			for _, c := range connections {
				data = append(data, connectionDTO(c))
			}
			connectionJSON(w, data)
		})
		r.Route("/{connection_id}", func(r chi.Router) {
			r.Get("/", connectionHandler(func(w http.ResponseWriter, req *http.Request, tenant, id uuid.UUID) error {
				c, err := repo.Get(req.Context(), tenant, id)
				if err == nil {
					connectionJSON(w, connectionDTO(c))
				}
				return err
			}))
			r.With(auth.RequireRole("tenant_admin")).Delete("/", connectionHandler(func(w http.ResponseWriter, req *http.Request, tenant, id uuid.UUID) error {
				if err := repo.Disconnect(req.Context(), tenant, id); err != nil {
					return err
				}
				w.WriteHeader(http.StatusNoContent)
				return nil
			}))
			r.Get("/capabilities", connectionHandler(func(w http.ResponseWriter, req *http.Request, tenant, id uuid.UUID) error {
				if _, err := repo.Get(req.Context(), tenant, id); err != nil {
					return err
				}
				states, err := repo.ListCapabilities(req.Context(), tenant, id)
				if err != nil {
					return err
				}
				type item struct {
					Capability commerce.Capability `json:"capability"`
					Enabled    bool                `json:"enabled"`
					Available  bool                `json:"available"`
					Reason     string              `json:"unavailable_reason,omitempty"`
				}
				data := make([]item, 0, len(states))
				for name, state := range states {
					data = append(data, item{name, state.Enabled, state.Available, state.UnavailableReason})
				}
				sort.Slice(data, func(i, j int) bool { return data[i].Capability < data[j].Capability })
				connectionJSON(w, data)
				return nil
			}))
		})
	})
}

func requestTenant(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	tenant, err := uuid.Parse(principal.TenantID)
	if err != nil || tenant == uuid.Nil {
		WriteError(w, r, &commerce.Error{Code: commerce.CodeForbidden, Message: "유효한 테넌트가 필요합니다."})
		return uuid.Nil, false
	}
	return tenant, true
}

func connectionHandler(fn func(http.ResponseWriter, *http.Request, uuid.UUID, uuid.UUID) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenant, ok := requestTenant(w, r)
		if !ok {
			return
		}
		id, err := uuid.Parse(chi.URLParam(r, "connection_id"))
		if err != nil || id == uuid.Nil {
			WriteError(w, r, &commerce.Error{Code: commerce.CodeInvalidRequest, Message: "연결 ID가 유효하지 않습니다."})
			return
		}
		if err = fn(w, r, tenant, id); err != nil {
			connectionError(w, r, err)
		}
	}
}

func connectionError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		err = &commerce.Error{Code: commerce.CodeConnectionNotFound, Message: "연결을 찾을 수 없습니다."}
	}
	WriteError(w, r, err)
}

func connectionJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
