import { BLOCK_LABELS } from "../blockShared";
import { CustomClassSection, ElementIdSection } from "./InspectorShared";

interface BookingInspectorProps {
  config: Record<string, unknown>;
  onConfigChange: (key: string, value: unknown) => void;
}

/** Inspector for booking: what it shows, then id and classes. */
export function BookingInspector({
  config: c,
  onConfigChange,
}: BookingInspectorProps) {
  return (
    <div>
      <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <p className="text-xs font-semibold uppercase tracking-wide text-(--color-muted)">
          {BLOCK_LABELS.booking}
        </p>
        <p className="text-xs text-(--color-muted) mt-1">
          Person, date, time and "Book" for an appointment product. The free
          days and times come from its calendars; the canvas shows sample
          ones. Shown on the site only for appointment products, and only
          while the shop is taking orders. On an appointment product the Buy
          Box shows nothing.
        </p>
      </div>

      <div className="px-4 border-b border-(--color-border)">
        <ElementIdSection config={c} onChange={onConfigChange} />
        <CustomClassSection config={c} onChange={onConfigChange} />
      </div>
    </div>
  );
}
