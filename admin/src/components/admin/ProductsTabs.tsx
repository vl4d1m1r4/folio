import { NavLink } from "react-router-dom";

/** The "Products | Categories" switch at the top of both pages. */
export function ProductsTabs() {
  const tab = ({ isActive }: { isActive: boolean }) =>
    `pb-2 text-sm border-b-2 ${
      isActive
        ? "border-(--color-text) text-(--color-text) font-medium"
        : "border-transparent text-(--color-muted) hover:text-(--color-text)"
    }`;
  return (
    <nav aria-label="Catalog" className="flex gap-6 border-b border-(--color-border) mb-6">
      <NavLink to="/admin/products" end className={tab}>
        Products
      </NavLink>
      <NavLink to="/admin/product-categories" className={tab}>
        Categories
      </NavLink>
    </nav>
  );
}
