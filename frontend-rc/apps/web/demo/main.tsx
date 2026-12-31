import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { storeCredential } from "../src/api/panel.js";
import { Runtime } from "../src/runtime/Runtime.js";
import "../src/styles.css";
import "./demo.css";
import { answer } from "./room.js";

window.fetch = answer;
storeCredential("demo");

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={new QueryClient()}>
      <div className="demo-bar">
        <span>Demostración, sin equipos de verdad</span>
        {/* La aplicación lo recoge y vuelve a su pantalla. */}
        <a href="/salir">Salir</a>
      </div>
      <Runtime />
    </QueryClientProvider>
  </StrictMode>,
);
