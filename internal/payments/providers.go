package payments

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// URLs are the browser facing return URL and the server facing notify URL for one
// order. They are computed once by the service so every provider builds the same
// pair.
type URLs struct {
	Notify string
	Return string
}

// ProviderConfig is the resolved configuration of one gateway call. Secrets are
// plaintext here and exist only for the duration of the call.
type ProviderConfig struct {
	Settings    ProviderSettings
	Secrets     map[string]string
	Currency    string
	NotifyURL   string
	ReturnURL   string
	PayerIP     string
	PayerOpenID string
	// Scene is "native", "h5" or "jsapi" for WeChat; other providers ignore it.
	Scene  string
	Client *http.Client
}

// Provider is one payment gateway adapter.
type Provider interface {
	ID() string
	SupportsCurrency(currency string) bool
	// Create starts a payment and returns the browser safe payload plus the
	// gateway order id when the gateway has one.
	Create(ctx context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error)
	// VerifyCallback validates a raw provider notification. It must not trust
	// the request body before the signature check succeeds.
	VerifyCallback(ctx context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error)
	// Query actively asks the gateway for the order state. It is used by the
	// return confirmation path and the reconciliation worker.
	Query(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error)
	// Refund asks the gateway to return amountMinor. refundID is the caller's
	// idempotency key sent as out_request_no / out_refund_no / Idempotency-Key.
	Refund(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID, reason string) (RefundResult, error)
}

// NewProviderRegistry builds the shipped adapters. Endpoints are injectable so
// tests can use httptest instead of the live gateways.
func NewProviderRegistry(client *http.Client) map[string]Provider {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return map[string]Provider{
		ProviderStripe: newStripeProvider(client),
		ProviderPayPal: newPayPalProvider(client),
		ProviderWeChat: newWeChatProvider(client),
		ProviderAlipay: newAlipayProvider(client),
		ProviderEpay:   newEpayProvider(client),
	}
}

// providerSecretFields is the closed set of credentials each adapter needs.
var providerSecretFields = map[string][]string{
	ProviderStripe: {"secret_key"},
	ProviderPayPal: {"client_secret"},
	ProviderAlipay: {"private_key", "public_key"},
	ProviderWeChat: {"private_key", "api_v3_key", "platform_public_key"},
	ProviderEpay:   {"key"},
}

// secretEnabled reports whether every required secret is present.
func providerConfigured(settings Settings, secrets map[string]string, provider string) bool {
	if !settings.IsConfiguredProvider(provider) {
		return false
	}
	requiredFields := providerSecretFields[provider]
	if provider == ProviderEpay && configuredEpayAlgorithm(settings.Providers[provider]) == EpayAlgorithmV2 {
		requiredFields = []string{"merchant_private_key", "platform_public_key"}
	}
	for _, field := range requiredFields {
		if strings.TrimSpace(secrets[provider+"."+field]) == "" {
			return false
		}
	}
	return true
}

// providerOrderURL joins the configured public base with an API path without
// allowing a doubled slash.
func providerOrderURL(base, path string) string {
	return strings.TrimRight(base, "/") + path
}

func providerError(provider string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrProvider, provider, err)
}
