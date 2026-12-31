import { randomBytes } from "node:crypto";
import { describe, expect, it } from "vitest";
import { open, seal } from "./secretbox.js";

const key = randomBytes(32);

describe("secretbox", () => {
  it("va y vuelve", () => {
    const sealed = seal(key, "token-secreto", "servidor-1");
    expect(open(key, sealed, "servidor-1")).toBe("token-secreto");
  });

  it("no deja el texto claro a la vista", () => {
    expect(seal(key, "token-secreto", "s1").toString("utf8")).not.toContain("token-secreto");
  });

  it("usa un nonce distinto cada vez", () => {
    const a = seal(key, "mismo", "s1");
    const b = seal(key, "mismo", "s1");
    expect(a.equals(b)).toBe(false);
  });

  it("rechaza el token movido a otra fila", () => {
    // Sin el `aad`, copiar el criptograma del servidor 1 sobre la fila del servidor 2
    // descifraría sin protestar y el panel del aula hablaría con el equipo equivocado.
    const sealed = seal(key, "token-secreto", "servidor-1");
    expect(() => open(key, sealed, "servidor-2")).toThrow();
  });

  it("rechaza otra clave", () => {
    const sealed = seal(key, "token-secreto", "s1");
    expect(() => open(randomBytes(32), sealed, "s1")).toThrow();
  });

  it("rechaza un criptograma manipulado", () => {
    const sealed = seal(key, "token-secreto", "s1");
    sealed[sealed.length - 1] ^= 0xff; // toca la etiqueta de autenticación
    expect(() => open(key, sealed, "s1")).toThrow();
  });

  it("rechaza un criptograma truncado en vez de leer fuera de rango", () => {
    expect(() => open(key, Buffer.alloc(8), "s1")).toThrow(/truncado/);
  });
});
