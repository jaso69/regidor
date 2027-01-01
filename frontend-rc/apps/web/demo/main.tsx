import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { storeCredential } from "../src/api/panel.js";
import { announce, tr } from "../src/idioma.js";
import { Runtime } from "../src/runtime/Runtime.js";
import "../src/styles.css";
import "./demo.css";
import { answer } from "./room.js";

announce();
window.fetch = answer;
storeCredential("demo");

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={new QueryClient()}>
      <div className="demo-bar">
        <span>{tr("Demostración, sin equipos de verdad", "Demo, with no real devices")}</span>
        {/* La aplicación lo recoge y vuelve a su pantalla. */}
        <a href="/salir">{tr("Salir", "Exit")}</a>
      </div>
      <Runtime />
    </QueryClientProvider>
  </StrictMode>,
);
