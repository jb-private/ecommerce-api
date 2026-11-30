package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jb-private/ecommerce-api/internal/auth"
	"github.com/jb-private/ecommerce-api/internal/provider/shopify"
	"github.com/jb-private/ecommerce-api/internal/store/postgres"
)

const oauthCookie = "__Host-shopify-oauth"

// ShopifyOAuth supplies dependencies for the Shopify installation routes.
type ShopifyOAuth struct {
	StoreWebhook                        func(context.Context, string, string, string, json.RawMessage) error
	Reads                               *LocalReads
	Connections                         *postgres.ConnectionRepository
	Verifier                            *auth.Verifier
	ClientID, ClientSecret, CallbackURL string
	SaveState                           func(context.Context, uuid.UUID, string, string, string, time.Time) error
	ConsumeState                        func(context.Context, uuid.UUID, string, string) (string, error)
	ReserveInstallation                 func(context.Context, uuid.UUID, string) error
	SaveInstallation                    func(context.Context, uuid.UUID, string, shopify.OfflineToken) error
}

func (o ShopifyOAuth) install(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())
	tenant, err := uuid.Parse(principal.TenantID)
	if err != nil || tenant == uuid.Nil {
		http.Error(w, "invalid tenant", http.StatusForbidden)
		return
	}
	var random [32]byte
	if _, err = rand.Read(random[:]); err != nil {
		http.Error(w, "could not start installation", http.StatusInternalServerError)
		return
	}
	state := hex.EncodeToString(random[:])
	shop := r.URL.Query().Get("shop")
	target, err := shopify.AuthorizationURL(shop, o.ClientID, o.CallbackURL, state)
	if err != nil {
		http.Error(w, "invalid installation request", http.StatusBadRequest)
		return
	}
	if err = o.SaveState(r.Context(), tenant, principal.Subject, shop, state, time.Now().Add(10*time.Minute)); err != nil {
		http.Error(w, "could not start installation", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: oauthCookie, Value: tenant.String() + "." + state, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	http.Redirect(w, r, target, http.StatusFound) //nolint:gosec // AuthorizationURL restricts the destination to a Shopify HTTPS host.
}

func (o ShopifyOAuth) callback(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	cookie, cookieErr := r.Cookie(oauthCookie)
	if err != nil || cookieErr != nil || shopify.VerifyCallback(query, []byte(o.ClientSecret)) != nil {
		http.Error(w, "invalid OAuth callback", http.StatusBadRequest)
		return
	}
	tenantValue, state, ok := strings.Cut(cookie.Value, ".")
	tenant, err := uuid.Parse(tenantValue)
	if !ok || err != nil || tenant == uuid.Nil || subtle.ConstantTimeCompare([]byte(state), []byte(query.Get("state"))) != 1 {
		http.Error(w, "invalid OAuth state", http.StatusBadRequest)
		return
	}
	shop := query.Get("shop")
	if _, err = o.ConsumeState(r.Context(), tenant, shop, state); err != nil {
		http.Error(w, "OAuth state could not be consumed", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: oauthCookie, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	if err = o.ReserveInstallation(r.Context(), tenant, shop); err != nil {
		http.Error(w, "could not reserve Shopify connection", http.StatusConflict)
		return
	}
	token, err := shopify.ExchangeCode(r.Context(), nil, shop, o.ClientID, o.ClientSecret, query.Get("code"))
	if err != nil {
		http.Error(w, "Shopify token exchange failed", http.StatusBadGateway)
		return
	}
	if err = o.SaveInstallation(r.Context(), tenant, shop, token); err != nil {
		http.Error(w, "could not save installation", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
