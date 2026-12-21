import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./styles/index.css";
import App from "./App";
import { applyThemeToDocument } from "./utils/theme";
import { loadCachedTheme } from "./utils/themeCache";

// Paint in the site's last known theme before the first request returns.
const cachedTheme = loadCachedTheme();
if (cachedTheme) applyThemeToDocument(cachedTheme);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
