// Package payments holds the card payment providers (cPay, Halkbank) behind
// one interface. It performs no I/O: it builds signed checkout forms and
// verifies signed callbacks.
package payments

import (
	"errors"
	"net/url"
	"sort"
)

// MockURL is the checkout URL of the built-in mock gateway page.
const MockURL = "/shop/pay/mock"

// Mode selects the gateway environment.
type Mode string

const (
	ModeMock Mode = "mock"
	ModeTest Mode = "test"
	ModeProd Mode = "prod"
)

// Valid reports whether m is a known mode.
func (m Mode) Valid() bool { return m == ModeMock || m == ModeTest || m == ModeProd }

// Settings is the non-secret provider configuration.
type Settings struct {
	Provider     string `json:"provider"`
	Mode         Mode   `json:"mode"`
	MerchantID   string `json:"merchant_id"`
	MerchantName string `json:"merchant_name"`
	CheckoutURL  string `json:"checkout_url,omitempty"` // override
	APIURL       string `json:"api_url,omitempty"`      // halk status API; required in production
}

// Secret holds the write-only credentials: cpay {"checksum_key"}, halk {"store_key"}
// plus the optional "api_username" and "api_password" of its status API.
type Secret map[string]string

// Checkout is what a provider needs to build the payment form.
type Checkout struct {
	Reference      string // attempt reference, unique
	AmountMinor    int64
	Currency       string // ISO alpha, e.g. "MKD"
	Lang           string
	OKURL, FailURL string
	Buyer          struct{ FirstName, LastName, Email, Phone string }
}

// Form is an auto-submitted POST form that sends the buyer to the gateway.
type Form struct {
	URL    string
	Fields map[string]string
}

// Status is the outcome of a verified callback.
type Status string

const (
	StatusSuccess    Status = "success"
	StatusFailed     Status = "failed"
	StatusUnresolved Status = "unresolved"
)

// Channel tells how a callback reached us.
type Channel string

const (
	ChannelBrowser Channel = "browser"
	ChannelPush    Channel = "push"
)

// Result is a verified callback.
type Result struct {
	Reference   string
	Status      Status
	AmountMinor int64
	Currency    string
	BankRef     string
	Raw         map[string]string
}

// Provider is one card gateway.
type Provider interface {
	ID() string
	SecretFields() []string
	Currencies() []string
	ValidateSettings(Settings) error
	BuildCheckout(Settings, Secret, Checkout) (Form, error)
	// FormReference returns the attempt reference of an issued checkout form.
	FormReference(fields map[string]string) (string, error)
	VerifyCallback(Settings, Secret, url.Values, Channel) (Result, error)
	MockReturn(Settings, Secret, Form, bool) (url.Values, error)
}

// ErrBadSignature means a callback did not carry a valid signature.
var ErrBadSignature = errors.New("payments: bad signature")

var registry = map[string]Provider{
	"cpay": CPay{},
	"halk": Halk{},
}

// Get returns the provider with the given id.
func Get(id string) (Provider, bool) {
	p, ok := registry[id]
	return p, ok
}

// IDs lists the provider ids, sorted.
func IDs() []string {
	ids := make([]string, 0, len(registry))
	for id := range registry {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
