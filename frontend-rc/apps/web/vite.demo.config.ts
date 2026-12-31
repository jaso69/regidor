import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

/** La demostración que lleva dentro la aplicación de Android (scripts/apk.sh). */
export default defineConfig({ root: "demo", base: "./", plugins: [react()] });
