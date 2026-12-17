import { useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import type { OrderStatus } from "../../api/types";
import { paymentState } from "../../components/admin/orderPayment";
import { formatPrice } from "../../utils/price";
import {
  EmailNotConfiguredBanner,
  STATUS_LABELS,
  PaymentBadge,
  StatusBadge,
  paymentLabel,
} from "../../components/admin/shopShared";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

function isStatus(s: string | null): s is OrderStatus {
  return !!s && s in STATUS_LABELS;
}

export default function OrdersPage() {
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const rawStatus = params.get("status");
  const status: OrderStatus | "" = isStatus(rawStatus) ? rawStatus : "";
  const q = params.get("q") ?? "";
  const awaiting = params.get("awaiting") === "1";
  const page = Math.max(1, Number(params.get("page")) || 1);
  const [search, setSearch] = useState(q);

  const { data: languages = [] } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const lang =
    languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";

  const filters = { status, q, page, awaitingPayment: awaiting };
  const { data, isLoading, error } = useQuery({
    queryKey: ["admin", "shop", "orders", filters],
    queryFn: () => adminApi.shop.listOrders(filters),
    placeholderData: keepPreviousData,
  });
  const orders = data?.items ?? [];
  const totalPages = Math.ceil((data?.total ?? 0) / (data?.limit ?? 20));

  /** Updates the URL filters; any filter change goes back to page 1. */
  function setFilters(next: {
    status?: string;
    q?: string;
    page?: number;
    awaiting?: boolean;
  }) {
    const merged = { status, q, page: 1, awaiting, ...next };
    const out = new URLSearchParams();
    if (merged.status) out.set("status", merged.status);
    if (merged.q) out.set("q", merged.q);
    if (merged.awaiting) out.set("awaiting", "1");
    if (merged.page > 1) out.set("page", String(merged.page));
    setParams(out);
  }

  return (
    <div>
      <EmailNotConfiguredBanner />
      <div className="flex justify-between items-center mb-6">
        <h1 className="text-2xl font-bold">Orders</h1>
      </div>

      <div className="flex flex-wrap gap-3 mb-4 items-center">
        <select
          aria-label="Status"
          value={status}
          onChange={(e) => setFilters({ status: e.target.value })}
          className={inputCls}
        >
          <option value="">All statuses</option>
          {(Object.keys(STATUS_LABELS) as OrderStatus[]).map((s) => (
            <option key={s} value={s}>
              {STATUS_LABELS[s]}
            </option>
          ))}
        </select>
        <label className="flex items-center gap-2 text-sm cursor-pointer">
          <input
            type="checkbox"
            checked={awaiting}
            onChange={(e) => setFilters({ awaiting: e.target.checked })}
            className="h-4 w-4 rounded border-(--color-border) accent-(--color-accent)"
          />
          Show awaiting payment
        </label>
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            setFilters({ q: search.trim() });
          }}
        >
          <input
            type="search"
            aria-label="Search orders"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Number, email or name"
            className={`${inputCls} w-64`}
          />
          <button
            type="submit"
            className="px-4 py-2 border border-(--color-border) rounded text-sm hover:bg-(--color-bg-surface)"
          >
            Search
          </button>
          {q && (
            <button
              type="button"
              onClick={() => {
                setSearch("");
                setFilters({ q: "" });
              }}
              className="px-2 text-sm text-(--color-muted) hover:text-(--color-text)"
            >
              Clear
            </button>
          )}
        </form>
      </div>

      {error && (
        <div className="mb-4 p-3 rounded border border-(--color-destructive) text-(--color-destructive) text-sm">
          {error.message}
        </div>
      )}

      <div className="bg-(--color-bg-surface) rounded-lg shadow overflow-x-auto border border-(--color-border)">
        <table className="min-w-full divide-y divide-(--color-border)">
          <thead className="bg-(--color-bg)">
            <tr>
              {["Number", "Date", "Buyer", "Email", "Total", "Status", "Payment"].map(
                (h) => (
                  <th
                    key={h}
                    className="px-4 py-3 text-left text-xs font-medium text-(--color-muted) uppercase"
                  >
                    {h}
                  </th>
                ),
              )}
            </tr>
          </thead>
          <tbody className="divide-y divide-(--color-border)">
            {isLoading ? (
              <tr>
                <td
                  colSpan={7}
                  className="px-4 py-8 text-center text-(--color-muted) text-sm"
                >
                  Loading…
                </td>
              </tr>
            ) : orders.length === 0 ? (
              <tr>
                <td
                  colSpan={7}
                  className="px-4 py-8 text-center text-(--color-muted) text-sm"
                >
                  {status || q ? "No orders match." : "No orders yet."}
                </td>
              </tr>
            ) : (
              orders.map((o) => (
                <tr
                  key={o.id}
                  className="hover:bg-(--color-bg) cursor-pointer text-sm text-(--color-text)"
                  onClick={() => navigate(`/admin/orders/${o.id}`)}
                >
                  <td className="px-4 py-3 font-medium">
                    <Link
                      to={`/admin/orders/${o.id}`}
                      onClick={(e) => e.stopPropagation()}
                      className="text-(--color-accent) hover:underline"
                    >
                      #{o.number}
                    </Link>
                  </td>
                  <td className="px-4 py-3 whitespace-nowrap">
                    {new Date(o.created_at).toLocaleString()}
                  </td>
                  <td className="px-4 py-3">{o.buyer_name}</td>
                  <td className="px-4 py-3 text-(--color-muted)">{o.email}</td>
                  <td className="px-4 py-3 whitespace-nowrap">
                    {formatPrice(o.total_minor, o.currency, lang)}
                  </td>
                  <td className="px-4 py-3">
                    <StatusBadge status={o.status} />
                    {o.awaiting_payment && (
                      <span className="ml-2 inline-block px-2 py-0.5 rounded text-xs bg-(--color-bg) border border-(--color-border) text-(--color-muted)">
                        Awaiting payment
                      </span>
                    )}
                  </td>
                  <td className="px-4 py-3">
                    <PaymentBadge state={paymentState(o)} />
                    <div className="text-xs text-(--color-muted) mt-1">
                      {paymentLabel(o.payment_method)}
                    </div>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {totalPages > 1 && (
        <div className="flex justify-between items-center mt-4">
          <button
            disabled={page <= 1}
            onClick={() => setFilters({ page: page - 1 })}
            className="px-3 py-1 border rounded text-sm disabled:opacity-40"
          >
            ← Prev
          </button>
          <span className="text-sm text-(--color-muted)">
            Page {page} of {totalPages}
          </span>
          <button
            disabled={page >= totalPages}
            onClick={() => setFilters({ page: page + 1 })}
            className="px-3 py-1 border rounded text-sm disabled:opacity-40"
          >
            Next →
          </button>
        </div>
      )}
    </div>
  );
}
