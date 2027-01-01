import { expect, test } from "vitest";
import { ENGLISH } from "./IconPicker.js";
import { ICON_THEMES } from "./iconos.js";

test("todos los temas tienen su nombre en inglés", () => {
  expect(Object.keys(ENGLISH)).toEqual(ICON_THEMES.map(([name]) => name));
});
