import { describe, expect, it } from "vitest";
import { LoginThrottle, lockoutFor } from "./throttle.js";

describe("lockoutFor", () => {
  it("regala los dos primeros fallos", () => {
    expect(lockoutFor(1)).toBe(0);
    expect(lockoutFor(2)).toBe(0);
  });

  it("escala 1s, 2s, 4s a partir del tercero", () => {
    expect(lockoutFor(3)).toBe(1000);
    expect(lockoutFor(4)).toBe(2000);
    expect(lockoutFor(5)).toBe(4000);
  });

  it("no desborda con un atacante insistente", () => {
    // Con `1000 << (n-3)` esto valdría 0 alrededor del fallo 34, dejando sin freno
    // precisamente a quien más insiste. Con `2 ** n` tiende a Infinity y el techo corta.
    for (const failures of [34, 40, 66, 1000]) {
      expect(lockoutFor(failures)).toBe(5 * 60_000);
    }
  });
});

describe("LoginThrottle", () => {
  it("insistir durante el bloqueo también penaliza", () => {
    const t = new LoginThrottle();
    const now = 1_000_000;

    t.fail("10.0.0.1", now);
    t.fail("10.0.0.1", now);
    expect(t.fail("10.0.0.1", now)).toBe(1000);

    // Cuarto intento, aún bloqueado: la espera sube a 2 s en vez de quedarse en 1 s.
    expect(t.fail("10.0.0.1", now)).toBe(2000);
    expect(t.fail("10.0.0.1", now)).toBe(4000);
  });

  it("no castiga a otras IPs", () => {
    const t = new LoginThrottle();
    const now = 1_000_000;
    for (let i = 0; i < 5; i++) t.fail("10.0.0.1", now);

    expect(t.retryAfterMs("10.0.0.1", now)).toBeGreaterThan(0);
    expect(t.retryAfterMs("10.0.0.2", now)).toBe(0);
  });

  it("un acierto limpia el historial", () => {
    const t = new LoginThrottle();
    const now = 1_000_000;
    for (let i = 0; i < 5; i++) t.fail("10.0.0.1", now);

    t.succeed("10.0.0.1");
    expect(t.retryAfterMs("10.0.0.1", now)).toBe(0);
    expect(t.fail("10.0.0.1", now)).toBe(0); // vuelve a tener fallos gratis
  });

  it("el bloqueo expira con el tiempo", () => {
    const t = new LoginThrottle();
    const now = 1_000_000;
    for (let i = 0; i < 3; i++) t.fail("10.0.0.1", now);

    expect(t.retryAfterMs("10.0.0.1", now + 500)).toBe(500);
    expect(t.retryAfterMs("10.0.0.1", now + 1000)).toBe(0);
  });
});
