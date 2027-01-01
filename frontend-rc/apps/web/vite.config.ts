import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [react()],
  test: {
    environment: "jsdom",
    setupFiles: ["./src/pruebas.ts"],
  },
  server: {
    port: 5173,
    // En desarrollo el navegador sigue viendo un solo origen. En producción los estáticos
    // los sirve el propio servidor, así que la cookie de sesión y la credencial del panel
    // viajan same-origin y jaso-rc nunca ve una petición de navegador.
    proxy: {
      "/api": { target: "http://127.0.0.1:8090", changeOrigin: false },
    },
  },
});
