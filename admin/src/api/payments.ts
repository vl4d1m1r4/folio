export type CardMode = "mock" | "test" | "prod";

export interface CardSettings {
  provider: string;
  mode: CardMode | "";
  merchant_id: string;
  merchant_name: string;
  checkout_url: string;
  /** Halk status API URL override; blank uses the sandbox (test) or epay.halkbank.mk (live). */
  api_url?: string;
}

export interface PaymentProviderInfo {
  id: string;
  secret_fields: string[];
  currencies: string[];
}

export interface CardPayments {
  enabled: boolean;
  settings: CardSettings;
  window_minutes: number;
  secret_set: boolean;
  secret_unreadable: boolean;
  ready: boolean;
  not_ready_reason: string;
  mock_available: boolean;
  /** The provider can ask the bank for a payment's status. */
  status_query: boolean;
  providers: PaymentProviderInfo[];
}

export interface CardForm {
  enabled: boolean;
  settings: CardSettings;
  window_minutes: number;
  secret: Record<string, string>;
}

export interface PaymentAttempt {
  id: number;
  order_id: number;
  provider: string;
  mode: string;
  reference: string;
  status: string;
  bank_ref: string;
  amount_minor: number;
  currency: string;
  created_at: string;
}

/**
 * The PUT body. The server never returns a secret, so one the user did not
 * touch is sent as `{}`, which keeps the stored value.
 */
export function cardFormPayload(form: CardForm, secretTouched: boolean) {
  const secret: Record<string, string> = {};
  if (secretTouched) {
    for (const [k, v] of Object.entries(form.secret)) {
      if (v.trim() !== "") secret[k] = v.trim();
    }
  }
  return {
    enabled: form.enabled,
    settings: form.settings,
    window_minutes: form.window_minutes,
    secret,
  };
}

const REASONS: Record<string, string> = {
  no_provider: "Choose a payment provider.",
  invalid_settings: "Fill in the merchant details.",
  no_secret: "Enter the provider's secret key.",
  secret_unreadable: "Key unreadable, enter it again",
  currency_unsupported:
    "The shop currency is not supported by this provider.",
  mock_disabled: "Mock mode is not enabled on this server.",
  public_url:
    "Set COMMERCE_PUBLIC_URL to the shop's public https address.",
};

/** Readable text for a `not_ready_reason`. */
export function notReadyText(reason: string): string {
  return REASONS[reason] ?? reason;
}

/**
 * The warning shown for Halk without API credentials: it has no server
 * push, so only the status query finds a payment whose buyer never returns.
 */
export function statusQueryWarning(
  provider: string,
  mode: string,
  statusQuery: boolean,
): string | null {
  if (provider !== "halk" || mode === "mock" || statusQuery) return null;
  return "Without API credentials, a payment is missed if the buyer doesn't return to the shop.";
}
