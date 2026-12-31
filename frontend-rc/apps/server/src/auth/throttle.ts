/**
 * Freno a la fuerza bruta del login, por IP. Copia el criterio de jaso-rc: los dos
 * primeros fallos son gratis (un humano se equivoca) y a partir del tercero la espera
 * crece 1 s, 2 s, 4 s… con techo de 5 minutos.
 *
 * Dos sutilezas que no son adorno:
 *
 *  1. **Insistir durante el bloqueo también penaliza** (`fail()` se llama también
 *     cuando la petición se rechaza por estar bloqueada). Si solo contaran los intentos
 *     que llegan a comparar la contraseña, a un atacante le bastaría con espaciarlos
 *     justo por encima del bloqueo mínimo para martillear a ~1 intento/s sin escalar.
 *
 *  2. **El techo se aplica sobre el resultado, no sobre el exponente.** Con un
 *     desplazamiento de bits (`1000 << (n-3)`) el valor desborda a 0 alrededor del
 *     fallo 34 en JavaScript, dejando sin freno precisamente al atacante más insistente.
 *     `2 ** n` tiende a `Infinity`, y `Math.min` lo corta.
 */

const FREE_ATTEMPTS = 2;
const BASE_LOCKOUT_MS = 1000;
const MAX_LOCKOUT_MS = 5 * 60_000;
/** Una IP que se porta bien deja de ocupar memoria. */
const FORGET_AFTER_MS = 60 * 60_000;

interface Entry {
  failures: number;
  lockedUntil: number;
  lastSeen: number;
}

export function lockoutFor(failures: number): number {
  if (failures <= FREE_ATTEMPTS) return 0;
  return Math.min(MAX_LOCKOUT_MS, BASE_LOCKOUT_MS * 2 ** (failures - FREE_ATTEMPTS - 1));
}

export class LoginThrottle {
  private entries = new Map<string, Entry>();

  /** Milisegundos que faltan para poder reintentar. 0 = adelante. */
  retryAfterMs(ip: string, now = Date.now()): number {
    const entry = this.entries.get(ip);
    if (!entry) return 0;
    return Math.max(0, entry.lockedUntil - now);
  }

  fail(ip: string, now = Date.now()): number {
    this.sweep(now);
    const entry = this.entries.get(ip) ?? { failures: 0, lockedUntil: 0, lastSeen: now };
    entry.failures++;
    entry.lastSeen = now;
    entry.lockedUntil = now + lockoutFor(entry.failures);
    this.entries.set(ip, entry);
    return Math.max(0, entry.lockedUntil - now);
  }

  /** Un acierto limpia el historial de esa IP. */
  succeed(ip: string): void {
    this.entries.delete(ip);
  }

  private sweep(now: number): void {
    if (this.entries.size < 1000) return;
    for (const [ip, entry] of this.entries) {
      if (now - entry.lastSeen > FORGET_AFTER_MS) this.entries.delete(ip);
    }
  }
}
