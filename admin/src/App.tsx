import { lazy, Suspense } from "react";
import {
  createBrowserRouter,
  RouterProvider,
  Navigate,
  useRouteError,
  isRouteErrorResponse,
} from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useSiteTheme } from "./hooks/useSiteTheme";
import { AuthProvider } from "./contexts/AuthContext";
import AdminLayout from "./layouts/AdminLayout";
import NotFoundPage from "./pages/NotFoundPage";

const LoginPage = lazy(() => import("./pages/admin/LoginPage"));
const Dashboard = lazy(() => import("./pages/admin/DashboardPage"));
const ArticlesPage = lazy(() => import("./pages/admin/ArticlesPage"));
const ArticleEdit = lazy(() => import("./pages/admin/ArticleEditPage"));
const ProductsPage = lazy(() => import("./pages/admin/ProductsPage"));
const ProductEdit = lazy(() => import("./pages/admin/ProductEditPage"));
const ProductCategoriesPage = lazy(
  () => import("./pages/admin/ProductCategoriesPage"),
);
const OrdersPage = lazy(() => import("./pages/admin/OrdersPage"));
const OrderDetailPage = lazy(() => import("./pages/admin/OrderDetailPage"));
const AppointmentsPage = lazy(() => import("./pages/admin/AppointmentsPage"));
const AppointmentDetailPage = lazy(
  () => import("./pages/admin/AppointmentDetailPage"),
);
const CalendarsPage = lazy(() => import("./pages/admin/CalendarsPage"));
const CalendarEditPage = lazy(() => import("./pages/admin/CalendarEditPage"));
const StaffPage = lazy(() => import("./pages/admin/StaffPage"));
const StaffEditPage = lazy(() => import("./pages/admin/StaffEditPage"));
const ShopSettingsPage = lazy(() => import("./pages/admin/ShopSettingsPage"));
const MediaPage = lazy(() => import("./pages/admin/MediaPage"));
const ContactsPage = lazy(() => import("./pages/admin/ContactsPage"));
const NewsletterPage = lazy(() => import("./pages/admin/NewsletterPage"));
const PagesPage = lazy(() => import("./pages/admin/PagesPage"));
const PageEditPage = lazy(() => import("./pages/admin/PageEditPage"));
const SettingsPage = lazy(() => import("./pages/admin/SettingsPage"));
const AccountPage = lazy(() => import("./pages/admin/AccountPage"));
const AgentsPage = lazy(() => import("./pages/admin/AgentsPage"));
const OAuthAuthorizePage = lazy(
  () => import("./pages/admin/OAuthAuthorizePage"),
);
const HomeBuilderPage = lazy(() => import("./pages/admin/HomeBuilderPage"));
const HeaderBuilderPage = lazy(() => import("./pages/admin/HeaderBuilderPage"));
const FooterBuilderPage = lazy(() => import("./pages/admin/FooterBuilderPage"));
const ArticleBuilderPage = lazy(
  () => import("./pages/admin/ArticleBuilderPage"),
);
const ProductBuilderPage = lazy(
  () => import("./pages/admin/ProductBuilderPage"),
);
const ProductCardBuilderPage = lazy(
  () => import("./pages/admin/ProductCardBuilderPage"),
);

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: 1, staleTime: 60_000 } },
});

function Loading() {
  return (
    <div className="min-h-screen flex items-center justify-center text-(--color-muted)">
      Loading…
    </div>
  );
}

function RouteError() {
  const error = useRouteError();
  if (isRouteErrorResponse(error) && error.status === 404)
    return <NotFoundPage />;
  const message =
    error instanceof Error ? error.message : "An unexpected error occurred.";
  return (
    <div className="min-h-screen flex items-center justify-center bg-(--color-bg)">
      <div className="max-w-md w-full mx-4 p-8 bg-(--color-bg-surface) rounded-lg shadow text-center space-y-4 border border-(--color-border)">
        <h1 className="text-2xl font-semibold">Something went wrong</h1>
        <p className="text-sm text-(--color-muted) font-mono break-all">
          {message}
        </p>
        <button
          onClick={() => window.location.assign("/")}
          className="px-4 py-2 bg-(--color-accent) text-white text-sm rounded hover:bg-(--color-accent-hover)"
        >
          Go home
        </button>
      </div>
    </div>
  );
}

const router = createBrowserRouter([
  {
    path: "/",
    element: <Navigate to="/admin" replace />,
    errorElement: <RouteError />,
  },
  {
    path: "/admin",
    element: <AdminLayout />,
    errorElement: <RouteError />,
    children: [
      {
        index: true,
        element: (
          <Suspense fallback={<Loading />}>
            <Dashboard />
          </Suspense>
        ),
      },
      {
        path: "articles",
        element: (
          <Suspense fallback={<Loading />}>
            <ArticlesPage />
          </Suspense>
        ),
      },
      {
        path: "articles/:id",
        element: (
          <Suspense fallback={<Loading />}>
            <ArticleEdit />
          </Suspense>
        ),
      },
      {
        path: "products",
        element: (
          <Suspense fallback={<Loading />}>
            <ProductsPage />
          </Suspense>
        ),
      },
      {
        path: "product-categories",
        element: (
          <Suspense fallback={<Loading />}>
            <ProductCategoriesPage />
          </Suspense>
        ),
      },
      {
        path: "products/:id",
        element: (
          <Suspense fallback={<Loading />}>
            <ProductEdit />
          </Suspense>
        ),
      },
      {
        path: "orders",
        element: (
          <Suspense fallback={<Loading />}>
            <OrdersPage />
          </Suspense>
        ),
      },
      {
        path: "orders/:id",
        element: (
          <Suspense fallback={<Loading />}>
            <OrderDetailPage />
          </Suspense>
        ),
      },
      {
        path: "appointments",
        element: (
          <Suspense fallback={<Loading />}>
            <AppointmentsPage />
          </Suspense>
        ),
      },
      {
        path: "appointments/:id",
        element: (
          <Suspense fallback={<Loading />}>
            <AppointmentDetailPage />
          </Suspense>
        ),
      },
      {
        path: "calendars",
        element: (
          <Suspense fallback={<Loading />}>
            <CalendarsPage />
          </Suspense>
        ),
      },
      {
        path: "calendars/:id",
        element: (
          <Suspense fallback={<Loading />}>
            <CalendarEditPage />
          </Suspense>
        ),
      },
      {
        path: "staff",
        element: (
          <Suspense fallback={<Loading />}>
            <StaffPage />
          </Suspense>
        ),
      },
      {
        path: "staff/:id",
        element: (
          <Suspense fallback={<Loading />}>
            <StaffEditPage />
          </Suspense>
        ),
      },
      {
        path: "shop-settings",
        element: (
          <Suspense fallback={<Loading />}>
            <ShopSettingsPage />
          </Suspense>
        ),
      },
      {
        path: "media",
        element: (
          <Suspense fallback={<Loading />}>
            <MediaPage />
          </Suspense>
        ),
      },
      {
        path: "contacts",
        element: (
          <Suspense fallback={<Loading />}>
            <ContactsPage />
          </Suspense>
        ),
      },
      {
        path: "newsletter",
        element: (
          <Suspense fallback={<Loading />}>
            <NewsletterPage />
          </Suspense>
        ),
      },
      {
        path: "pages",
        element: (
          <Suspense fallback={<Loading />}>
            <PagesPage />
          </Suspense>
        ),
      },
      {
        path: "pages/:id",
        element: (
          <Suspense fallback={<Loading />}>
            <PageEditPage />
          </Suspense>
        ),
      },
      {
        path: "settings",
        element: (
          <Suspense fallback={<Loading />}>
            <SettingsPage />
          </Suspense>
        ),
      },
      {
        path: "agents",
        element: (
          <Suspense fallback={<Loading />}>
            <AgentsPage />
          </Suspense>
        ),
      },
      {
        path: "account",
        element: (
          <Suspense fallback={<Loading />}>
            <AccountPage />
          </Suspense>
        ),
      },
      {
        path: "home-builder",
        element: (
          <Suspense fallback={<Loading />}>
            <HomeBuilderPage />
          </Suspense>
        ),
      },
      {
        path: "header-builder",
        element: (
          <Suspense fallback={<Loading />}>
            <HeaderBuilderPage />
          </Suspense>
        ),
      },
      {
        path: "footer-builder",
        element: (
          <Suspense fallback={<Loading />}>
            <FooterBuilderPage />
          </Suspense>
        ),
      },
      {
        path: "article-builder",
        element: (
          <Suspense fallback={<Loading />}>
            <ArticleBuilderPage />
          </Suspense>
        ),
      },
      {
        path: "product-builder",
        element: (
          <Suspense fallback={<Loading />}>
            <ProductBuilderPage />
          </Suspense>
        ),
      },
      {
        path: "product-card-builder",
        element: (
          <Suspense fallback={<Loading />}>
            <ProductCardBuilderPage />
          </Suspense>
        ),
      },
    ],
  },
  {
    path: "/admin/login",
    element: (
      <Suspense fallback={<Loading />}>
        <LoginPage />
      </Suspense>
    ),
    errorElement: <RouteError />,
  },
  {
    path: "/admin/oauth/authorize",
    element: (
      <Suspense fallback={<Loading />}>
        <OAuthAuthorizePage />
      </Suspense>
    ),
    errorElement: <RouteError />,
  },
  { path: "*", element: <NotFoundPage /> },
]);

function SiteTheme() {
  useSiteTheme();
  return null;
}

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <SiteTheme />
      <AuthProvider>
        <RouterProvider router={router} />
      </AuthProvider>
    </QueryClientProvider>
  );
}
