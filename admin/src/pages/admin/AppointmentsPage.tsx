import { useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import type { AppointmentFilters, AppointmentStatus } from "../../api/types";
import {
  AppointmentStatusBadge,
  PaymentBadge,
  StatusBadge,
} from "../../components/admin/shopShared";
import {
  APPOINTMENT_STATUS_LABELS,
  formatSlot,
} from "../../components/admin/booking/appointments";
import { useBookingLookups } from "../../components/admin/booking/useBookingLookups";
import NewAppointmentDialog from "../../components/admin/booking/NewAppointmentDialog";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

const COLUMNS = [
  "Customer",
  "Appointment",
  "Order",
  "Payment",
  "Date",
  "Start",
  "Zone",
  "Duration",
  "Product",
  "Person",
  "Qty",
];

const isStatus = (s: string | null): s is AppointmentStatus =>
  !!s && s in APPOINTMENT_STATUS_LABELS;
const isDate = (s: string | null) => !!s && /^\d{4}-\d{2}-\d{2}$/.test(s);
const posInt = (s: string | null) => {
  const n = Number(s);
  return Number.isInteger(n) && n > 0 ? n : undefined;
};

export default function AppointmentsPage() {
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const [creating, setCreating] = useState(false);
  const { services, calendars, person, serviceName } = useBookingLookups();

  const rawStatus = params.get("status");
  const filters: AppointmentFilters = {
    from: isDate(params.get("from")) ? params.get("from")! : "",
    to: isDate(params.get("to")) ? params.get("to")! : "",
    product_id: posInt(params.get("product")),
    calendar_id: posInt(params.get("person")),
    status: isStatus(rawStatus) ? rawStatus : "",
    review: params.get("review") === "1",
    sort: params.get("sort") === "start_desc" ? "start_desc" : "start_asc",
    page: Math.max(1, Number(params.get("page")) || 1),
  };
  const page = filters.page!;

  const { data, isLoading, error } = useQuery({
    queryKey: ["admin", "shop", "appointments", filters],
    queryFn: () => adminApi.shop.listAppointments(filters),
    placeholderData: keepPreviousData,
  });
  const rows = data?.items ?? [];
  const totalPages = Math.ceil((data?.total ?? 0) / (data?.limit ?? 20));
  const filtered =
    !!filters.from || !!filters.to || !!filters.product_id || !!filters.calendar_id ||
    !!filters.status || filters.review;

  /** Updates the URL filters; any filter change goes back to page 1. */
  function setFilters(next: Partial<Record<"from" | "to" | "product" | "person" | "status" | "review" | "sort" | "page", string>>) {
    const out = new URLSearchParams(params);
    out.delete("page");
    for (const [k, v] of Object.entries(next)) {
      if (v) out.set(k, v);
      else out.delete(k);
    }
    setParams(out);
  }

  // Persons: every calendar, named by its staff profile.
  const persons = calendars.map((c) => ({ id: c.id, name: person(c.id) }));

  return (
    <div>
      <div className="flex justify-between items-center mb-6">
        <h1 className="text-2xl font-bold">Appointments</h1>
        <button
          type="button"
          onClick={() => setCreating(true)}
          className="px-4 py-2 rounded text-sm btn-accent"
        >
          New appointment
        </button>
      </div>

      <div className="flex flex-wrap gap-3 mb-4 items-end">
        <label className="text-xs text-(--color-muted) space-y-1">
          <span className="block">From</span>
          <input
            type="date"
            aria-label="From date"
            value={filters.from}
            onChange={(e) => setFilters({ from: e.target.value })}
            className={inputCls}
          />
        </label>
        <label className="text-xs text-(--color-muted) space-y-1">
          <span className="block">To</span>
          <input
            type="date"
            aria-label="To date"
            value={filters.to}
            onChange={(e) => setFilters({ to: e.target.value })}
            className={inputCls}
          />
        </label>
        <select
          aria-label="Product"
          value={filters.product_id ?? ""}
          onChange={(e) => setFilters({ product: e.target.value })}
          className={inputCls}
        >
          <option value="">All services</option>
          {services.map((p) => (
            <option key={p.id} value={p.id}>
              {serviceName(p.id)}
            </option>
          ))}
        </select>
        <select
          aria-label="Person"
          value={filters.calendar_id ?? ""}
          onChange={(e) => setFilters({ person: e.target.value })}
          className={inputCls}
        >
          <option value="">All persons</option>
          {persons.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>
        <select
          aria-label="Status"
          value={filters.status}
          onChange={(e) => setFilters({ status: e.target.value })}
          className={inputCls}
        >
          <option value="">All bookings</option>
          {Object.entries(APPOINTMENT_STATUS_LABELS).map(([s, label]) => (
            <option key={s} value={s}>
              {label}
            </option>
          ))}
        </select>
        <label className="flex items-center gap-2 text-sm py-2">
          <input
            type="checkbox"
            checked={filters.review}
            onChange={(e) => setFilters({ review: e.target.checked ? "1" : "" })}
          />
          Needs review
        </label>
        {filtered && (
          <button
            type="button"
            onClick={() => setParams(new URLSearchParams())}
            className="px-2 py-2 text-sm text-(--color-muted) hover:text-(--color-text)"
          >
            Clear filters
          </button>
        )}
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
              {COLUMNS.map((h) => (
                <th
                  key={h}
                  className="px-3 py-3 text-left text-xs font-medium text-(--color-muted) uppercase whitespace-nowrap"
                >
                  {h === "Date" ? (
                    <button
                      type="button"
                      className="uppercase hover:text-(--color-text)"
                      aria-label={
                        filters.sort === "start_desc" ? "Sort by date, oldest first" : "Sort by date, newest first"
                      }
                      onClick={() =>
                        setFilters({ sort: filters.sort === "start_desc" ? "" : "start_desc" })
                      }
                    >
                      Date {filters.sort === "start_desc" ? "↓" : "↑"}
                    </button>
                  ) : (
                    h
                  )}
                </th>
              ))}
            </tr>
          </thead>
          <tbody className="divide-y divide-(--color-border)">
            {isLoading ? (
              <tr>
                <td colSpan={COLUMNS.length} className="px-4 py-8 text-center text-(--color-muted) text-sm">
                  Loading…
                </td>
              </tr>
            ) : rows.length === 0 ? (
              <tr>
                <td colSpan={COLUMNS.length} className="px-4 py-8 text-center text-(--color-muted) text-sm">
                  {filtered ? "No appointments match." : "No appointments yet."}
                </td>
              </tr>
            ) : (
              rows.map((a) => {
                const [date, times] = formatSlot(a.start_utc, a.end_utc, a.calendar_tz).split(" ");
                return (
                  <tr
                    key={a.id}
                    className="hover:bg-(--color-bg) cursor-pointer text-sm text-(--color-text)"
                    onClick={() => navigate(`/admin/appointments/${a.id}`)}
                  >
                    <td className="px-3 py-3">
                      {a.customer_name || (a.guest ? "Guest" : "—")}
                      {a.guest && a.customer_name && (
                        <div className="text-xs text-(--color-muted)">Guest</div>
                      )}
                    </td>
                    <td className="px-3 py-3 whitespace-nowrap">
                      <Link
                        to={`/admin/appointments/${a.id}`}
                        onClick={(e) => e.stopPropagation()}
                        className="text-(--color-accent) hover:underline font-medium"
                      >
                        #{a.id}
                      </Link>{" "}
                      <AppointmentStatusBadge status={a.status} />
                      {a.needs_review && (
                        <div className="text-xs text-(--color-destructive) mt-1">Needs review</div>
                      )}
                    </td>
                    <td className="px-3 py-3 whitespace-nowrap">
                      {a.order_id ? (
                        <>
                          <Link
                            to={`/admin/orders/${a.order_id}`}
                            onClick={(e) => e.stopPropagation()}
                            className="text-(--color-accent) hover:underline"
                          >
                            #{a.order_number}
                          </Link>{" "}
                          {a.order_status && <StatusBadge status={a.order_status} />}
                        </>
                      ) : (
                        <span className="text-(--color-muted)">—</span>
                      )}
                    </td>
                    <td className="px-3 py-3">
                      <PaymentBadge state={a.payment_state} />
                    </td>
                    <td className="px-3 py-3 whitespace-nowrap">{date}</td>
                    <td className="px-3 py-3 whitespace-nowrap">{times}</td>
                    <td className="px-3 py-3 whitespace-nowrap text-(--color-muted)">{a.calendar_tz}</td>
                    <td className="px-3 py-3 whitespace-nowrap">{a.duration_min} min</td>
                    <td className="px-3 py-3">{a.product_title || serviceName(a.product_id)}</td>
                    <td className="px-3 py-3">{person(a.calendar_id)}</td>
                    <td className="px-3 py-3 text-right">{a.qty}</td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>

      {totalPages > 1 && (
        <div className="flex justify-between items-center mt-4">
          <button
            disabled={page <= 1}
            onClick={() => setFilters({ page: String(page - 1) })}
            className="px-3 py-1 border rounded text-sm disabled:opacity-40"
          >
            ← Prev
          </button>
          <span className="text-sm text-(--color-muted)">
            Page {page} of {totalPages}
          </span>
          <button
            disabled={page >= totalPages}
            onClick={() => setFilters({ page: String(page + 1) })}
            className="px-3 py-1 border rounded text-sm disabled:opacity-40"
          >
            Next →
          </button>
        </div>
      )}

      {creating && (
        <NewAppointmentDialog
          onClose={() => setCreating(false)}
          onCreated={(a) => {
            setCreating(false);
            navigate(`/admin/appointments/${a.id}`);
          }}
        />
      )}
    </div>
  );
}
