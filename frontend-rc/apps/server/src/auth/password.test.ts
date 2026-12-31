import { describe, expect, it } from "vitest";
import { hashPassword, verifyPassword } from "./password.js";

describe("contraseñas", () => {
  it("acepta la correcta y rechaza la incorrecta", async () => {
    const stored = await hashPassword("contraseña-larga-123");
    expect(await verifyPassword("contraseña-larga-123", stored)).toBe(true);
    expect(await verifyPassword("contraseña-larga-124", stored)).toBe(false);
  });

  it("usa una sal distinta cada vez", async () => {
    expect(await hashPassword("misma")).not.toBe(await hashPassword("misma"));
  });

  it("rechaza un hash con formato ajeno en vez de reventar", async () => {
    for (const stored of ["", "bcrypt$x", "scrypt$a$b$c$d$e", "scrypt$32768$8$1$$"]) {
      expect(await verifyPassword("lo-que-sea", stored)).toBe(false);
    }
  });
});
