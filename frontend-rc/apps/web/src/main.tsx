import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router-dom";
import { App } from "./App.js";
import { announce } from "./idioma.js";
import "./styles.css";

announce();

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Una tablet de pared vive semanas sin recargar: refrescar al volver a la pestaña
      // no aporta nada y sí lanza peticiones contra equipos AV lentos.
      refetchOnWindowFocus: false,
      retry: 1,
    },
  },
});

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </QueryClientProvider>
  </StrictMode>,
);
