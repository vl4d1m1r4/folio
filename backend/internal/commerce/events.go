package commerce

// Event is a commerce webhook body. Duplicated from commerce's store.Event
// (and store.Order for its "order"); the module must not be imported.
type Event struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
	// PreviousStatus is the status before a change; nil for order.created.
	PreviousStatus *string `json:"previous_status"`
	Order          Order   `json:"order"`
}

// Event types.
const (
	EventOrderCreated       = "order.created"
	EventOrderPaid          = "order.paid"
	EventOrderStatusChanged = "order.status_changed"
	EventOrderCancelled     = "order.cancelled"
)

// Order statuses and payment methods used by Folio.
const (
	StatusShipped = "shipped"
	PaymentCOD    = "cod"
)

type Buyer struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

type Address struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
}

// OrderLine is a bought variant as commerce snapshotted it.
type OrderLine struct {
	Title          string `json:"title"`
	SKU            string `json:"sku"`
	Qty            int    `json:"qty"`
	UnitPriceMinor int64  `json:"unit_price_minor"`
	LineTotalMinor int64  `json:"line_total_minor"`
	VATRateBP      int    `json:"vat_rate_bp"`
	VATMinor       int64  `json:"vat_minor"`
	VariantID      int64  `json:"variant_id"`
	ProductID      int64  `json:"product_id"`
}

// Order is commerce's admin order JSON. Money is in minor units.
type Order struct {
	ID            int64       `json:"id"`
	Number        int64       `json:"number"`
	Token         string      `json:"token"`
	Status        string      `json:"status"`
	Lang          string      `json:"lang"`
	Currency      string      `json:"currency"`
	PaymentMethod string      `json:"payment_method"`
	CreatedAt     string      `json:"created_at"`
	Buyer         Buyer       `json:"buyer"`
	Address       Address     `json:"address"`
	Note          string      `json:"note"`
	ShippingZone  string      `json:"shipping_zone"`
	Lines         []OrderLine `json:"lines"`
	Subtotal      int64       `json:"subtotal_minor"`
	Shipping      int64       `json:"shipping_minor"`
	ShippingVAT   int64       `json:"shipping_vat_minor"`
	VATTotal      int64       `json:"vat_total_minor"`
	Total         int64       `json:"total_minor"`
	InternalNote  string      `json:"internal_note"`
	PaidAt        *string     `json:"paid_at"`
}
