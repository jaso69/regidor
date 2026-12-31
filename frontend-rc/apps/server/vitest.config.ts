import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    env: {
      // El servidor loguea cada petición a nivel info; en los tests solo estorba.
      JASO_PANEL_LOG_LEVEL: "silent",
    },
  },
});
