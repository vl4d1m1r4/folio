package commerce

// Event is a commerce webhook body. Duplicated from commerce's store.Event
// (and store.Order for its "order"); the module must not be imported.
type Event struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
	// PreviousStatus is the status before a change; nil for order.created.
	PreviousStatus *string `json:"previous_status"`
	// Reason says why commerce itself made a change ("unpaid": cancelled
	// for non-payment); empty otherwise.
	Reason string `json:"reason,omitempty"`
	Order  Order  `json:"order"`
	// Appointment is the appointment an appointment.* event is about, as it
	// is now (its order is Order); nil on order events.
	Appointment *OrderAppointment `json:"appointment,omitempty"`
}

// Event types.
const (
	EventOrderCreated       = "order.created"
	EventOrderPaid          = "order.paid"
	EventOrderStatusChanged = "order.status_changed"
	EventOrderCancelled     = "order.cancelled"
	// EventOrderPaymentReview: a payment came in after the order was
	// cancelled.
	EventOrderPaymentReview = "order.payment_review"
	// EventAppointmentMoved: the admin moved an appointment of the order.
	EventAppointmentMoved = "appointment.moved"
	// EventAppointmentCancelled: the admin cancelled an appointment of the
	// order (the order itself is unchanged).
	EventAppointmentCancelled = "appointment.cancelled"
)

// ReasonUnpaid is the Reason of a cancellation for non-payment.
const ReasonUnpaid = "unpaid"

// ReasonReplaced is the Reason of a cancellation because the buyer started a
// new checkout (a card order replaced by another).
const ReasonReplaced = "replaced"

// Order statuses and payment methods used by Folio.
const (
	StatusShipped       = "shipped"
	PaymentCOD          = "cod"
	PaymentBankTransfer = "bank_transfer"
	PaymentCard         = "card"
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
	// Appointment is set on a booking line only.
	Appointment *OrderAppointment `json:"appointment,omitempty"`
}

// OrderAppointment is a booking line's appointment (commerce's
// store.OrderAppointment). Times are RFC3339 UTC.
type OrderAppointment struct {
	ID          int64   `json:"id"`
	CalendarID  int64   `json:"calendar_id"`
	Start       string  `json:"start_utc"`
	End         string  `json:"end_utc"`
	CalendarTZ  string  `json:"calendar_tz"`
	BuyerTZ     string  `json:"buyer_tz"`
	DurationMin int     `json:"duration_min"`
	BaseMinor   int64   `json:"base_minor"`
	FeeMinor    int64   `json:"fee_minor"`
	Status      string  `json:"status"`
	PayBy       *string `json:"pay_by"`
	NeedsReview string  `json:"needs_review"`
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
	// PaymentReview: a payment came in after the order was cancelled.
	PaymentReview bool `json:"payment_review"`
	// NeedsShipping: the order has a line that is not a booking line.
	NeedsShipping bool `json:"needs_shipping"`
}

// HasAppointment reports whether any line of the order is a booking line.
func (o Order) HasAppointment() bool {
	for _, l := range o.Lines {
		if l.Appointment != nil {
			return true
		}
	}
	return false
}
