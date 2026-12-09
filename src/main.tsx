import React from "react";
import ReactDOM from "react-dom/client";

import App from "./App";
import { applyAccent, readAccent } from "./lib/accent";
import "./index.css";

applyAccent(
  readAccent(),
  document.documentElement.dataset.theme === "light" ? "light" : "dark",
);

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
