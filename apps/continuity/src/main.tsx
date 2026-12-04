import React from "react";
import { createRoot } from "react-dom/client";
import { installBHGTabIcon } from "../../shared/BrandIdentity";
import App from "./App";
import "../../shared/seasonal.css";

installBHGTabIcon();

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
