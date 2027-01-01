import { expect, test } from "vitest";
import { isEnglish } from "./idioma.js";

test("sigue al navegador, salvo que se haya elegido otro", () => {
  for (const browser of ["es-ES", "es", "es-MX", "ca-ES", "gl"]) expect(isEnglish(null, browser)).toBe(false);
  for (const browser of ["en-US", "de-DE", "fr"]) expect(isEnglish(null, browser)).toBe(true);
  expect(isEnglish("en", "es-ES")).toBe(true);
  expect(isEnglish("es", "en-US")).toBe(false);
});
