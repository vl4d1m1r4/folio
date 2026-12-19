/**
 * Fetches per-language UI strings from backend settings.
 * Returns { [langCode]: { [key]: string } }
 * Falls back to built-in English defaults if backend is unavailable.
 */
const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";

const EN_DEFAULTS = {
  contact_title: "Contact",
  contact_intro: "Fill in the form below and we'll get back to you.",
  contact_first_name: "First name",
  contact_last_name: "Last name",
  contact_company: "Company",
  contact_email: "Email",
  contact_phone: "Phone",
  contact_message: "Message",
  contact_submit: "Send message",
  contact_success: "Thank you for your message — we'll be in touch soon!",
  contact_error: "Something went wrong. Please try again.",
  unsubscribe_title: "Unsubscribe",
  unsubscribe_intro:
    "Enter your email address below to unsubscribe from the newsletter.",
  unsubscribe_email_placeholder: "Your email address",
  unsubscribe_submit: "Unsubscribe",
  unsubscribe_success: "You have been unsubscribed successfully.",
  articles_title: "Articles",
  articles_intro: "Articles, guides and news.",
  articles_all_filter: "All",
  articles_no_results: "No articles found for this tag.",
  articles_no_articles: "No articles published yet. Check back soon.",
  article_home: "Home",
  article_read_more: "Read more",
  article_back: "Back to Articles",
  article_updated: "Updated",
  form_verification_failed: "Please complete the verification and try again.",
  reading_time_suffix: "min read",
  products_title: "Products",
  products_intro: "Browse our products.",
  products_all_filter: "All",
  products_no_products: "No products yet. Check back soon.",
  product_price_from: "From",
  product_back: "Back to Products",
  products_view_all: "View all →",
  products_none_found: "No products found.",
  search_title: "Search",
  search_placeholder: "Search products…",
  nav_menu: "Menu",
  search_see_all: "See all results",
  search_no_results: "No products match your search.",
  search_count: "Products found: {count}",
  search_loading: "Searching…",
  search_all_categories: "All categories",
  search_sale_filter: "On sale only",
  search_sale_title: "On sale",
  search_more: "Show more",
  search_no_js: "Search needs JavaScript.",
  search_error: "Search is not available right now.",
  email_order_confirmed_subject: "Order #{number} confirmed",
  email_order_confirmed_intro:
    "Thank you for your order. We will contact you when it ships.",
  email_owner_new_order_subject: "New order #{number}",
  email_order_shipped_subject: "Your order #{number} has shipped",
  email_order_shipped_intro: "Your order is on its way.",
  email_order_cancelled_subject: "Order #{number} cancelled",
  email_order_cancelled_intro:
    "Your order has been cancelled. If you have questions, reply to this email.",
  email_items: "Items",
  email_shipping: "Shipping",
  email_total: "Total",
  email_vat_included: "incl. VAT",
  email_shipping_address: "Shipping address",
  email_payment_cod: "Payment: cash on delivery",
  email_payment_bank_transfer: "Payment: bank transfer",
  email_order_received_subject: "Order #{number} received",
  email_order_received_intro:
    "Thank you. Your order is reserved until {pay_by}. Please pay by bank transfer:",
  email_booking_confirmed_subject: "Booking #{number} confirmed",
  email_order_unpaid_subject: "Order #{number} cancelled — not paid",
  email_order_unpaid_intro: "We did not receive payment in time, so your booking was released.",
  email_owner_payment_review_subject: "Late payment on cancelled order #{number}",
  email_appointment: "Appointment",
  email_appointment_with: "with {name}",
  email_appointment_moved_subject: "Your appointment has moved",
  email_appointment_cancelled_subject: "Your appointment was cancelled",
  email_contact_subject: "New contact from {name}",
  email_contact_name: "Name",
  email_contact_email: "Email",
  email_contact_company: "Company",
  email_contact_phone: "Phone",
  email_contact_message: "Message",
  email_test_subject: "Test email from {site}",
  email_test_intro: "This is a test email sent from your site's admin panel.",
  email_test_success: "If you received it, email delivery works.",
  email_contact_confirmation_subject: "We received your message",
  email_contact_confirmation_intro:
    "Thank you for your message. We will get back to you soon. This is a copy of what you sent:",
  cart_title: "Cart",
  cart_empty: "Your cart is empty.",
  cart_add: "Add to cart",
  cart_added: "Added to cart.",
  cart_view: "View cart",
  cart_checkout: "Checkout",
  cart_subtotal: "Subtotal",
  cart_remove: "Remove",
  cart_qty: "Quantity",
  cart_close: "Close",
  cart_changed: "Some prices or availability changed. Please review your cart.",
  cart_unavailable: "No longer available",
  product_sold_out: "Sold out",
  product_choose_options: "Please choose all options.",
  shop_error_insufficient_stock: "Not enough stock for one of the items.",
  shop_error_unavailable: "An item in your cart is no longer available.",
  shop_error_invalid_quantity: "Please enter a quantity between 1 and 99.",
  shop_error_generic: "Something went wrong. Please try again.",
  cart_decrease: "Decrease quantity",
  cart_increase: "Increase quantity",
  checkout_title: "Checkout",
  checkout_contact: "Contact details",
  checkout_name: "Full name",
  checkout_email: "Email",
  checkout_phone: "Phone",
  checkout_address: "Shipping address",
  checkout_line1: "Address",
  checkout_line2: "Apartment, floor (optional)",
  checkout_city: "City",
  checkout_postal: "Postal code",
  checkout_country: "Country",
  checkout_note: "Note for the order (optional)",
  checkout_shipping: "Shipping",
  checkout_free: "Free",
  checkout_vat_included: "incl. VAT",
  checkout_total: "Total",
  checkout_payment: "Payment",
  checkout_cod: "Cash on delivery",
  checkout_bank_transfer: "Bank transfer",
  checkout_bank_transfer_instructions:
    "Pay by bank transfer to account … (set this text on the Translations tab)",
  checkout_pay_card: "Card",
  checkout_place_order: "Place order",
  order_title: "Order",
  order_thanks: "Thank you! Your order #{number} has been received.",
  order_not_found: "We could not find this order.",
  order_pay_now: "Pay now",
  order_payment_failed: "The payment did not go through. You can try again.",
  order_awaiting_payment: "Awaiting payment",
  order_payment_pending: "We are confirming your payment.",
  order_pay_by: "Please pay by {time}. Unpaid bookings are released after that.",
  order_status_awaiting_fulfillment: "Being prepared",
  order_status_shipped: "Shipped",
  order_status_completed: "Completed",
  order_status_cancelled: "Cancelled",
  order_status_refunded: "Refunded",
  shop_error_invalid_field: "Please check the highlighted fields.",
  shop_error_cart_empty: "Your cart is empty.",
  shop_error_no_shipping: "We don't ship to this country.",
  shop_error_shop_closed: "The shop is not taking orders right now.",
  shop_error_method_unavailable: "This payment method is not available.",
  shop_error_cart_changed: "Some prices or availability changed. Please review your order.",
  booking_instruction: "Choose a person and book a time",
  booking_person: "Therapist",
  booking_person_placeholder: "Choose…",
  booking_date: "Date",
  booking_time: "Time",
  booking_time_zone: "Time zone",
  booking_morning: "Morning",
  booking_afternoon: "Afternoon",
  booking_evening: "Evening",
  booking_price: "Price",
  booking_book: "Book appointment",
  booking_prev_month: "Previous month",
  booking_next_month: "Next month",
  booking_no_times: "No free times on this day.",
  booking_no_days: "No free days this month.",
  booking_loading: "Loading…",
  booking_slot_taken: "This time is no longer available. Please choose another.",
  booking_hold_expires: "Reserved until {time}",
  booking_hold_expired: "Reservation expired — choose the time again.",
  booking_error: "Booking is not available right now.",
  booking_duration: "{minutes} min",
  booking_with: "with {name}",
};

export default async function () {
  let stored = {};
  try {
    const res = await fetch(`${BACKEND_URL}/api/v1/config/ui-strings`);
    if (res.ok) {
      const data = await res.json();
      if (data && typeof data === "object") stored = data;
    }
  } catch {
    console.warn("[folio] Could not fetch ui-strings — using defaults.");
  }

  // Merge each lang on top of EN_DEFAULTS, and ensure "en" always has all defaults
  const enStored = stored["en"] ?? {};
  const merged = { en: { ...EN_DEFAULTS, ...enStored } };

  // Every configured language needs an entry, even with no saved strings,
  // or its labels render empty.
  let langCodes = Object.keys(stored);
  let defaultLang = "en";
  try {
    const res = await fetch(`${BACKEND_URL}/api/v1/config/languages`);
    if (res.ok) {
      const languages = await res.json();
      if (Array.isArray(languages)) {
        langCodes = [...new Set([...langCodes, ...languages.map((l) => l.code)])];
        defaultLang = (languages.find((l) => l.default) ?? languages[0])?.code ?? "en";
      }
    }
  } catch {
    console.warn("[folio] Could not fetch languages for ui-strings.");
  }

  // Other languages fall back key by key to the default language's stored
  // value, then to the merged English one (English itself never falls back:
  // it has the built-in defaults). The admin shows the same fallback as each
  // field's placeholder.
  const defaults = defaultLang === "en" ? {} : (stored[defaultLang] ?? {});
  for (const lang of langCodes) {
    if (lang === "en") continue;
    const values = stored[lang] ?? {};
    merged[lang] = {};
    for (const key of Object.keys(EN_DEFAULTS)) {
      merged[lang][key] = values[key] || defaults[key] || merged["en"][key];
    }
  }

  return merged;
}
