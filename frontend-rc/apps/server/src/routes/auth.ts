import type { FastifyInstance, FastifyReply } from "fastify";
import { z } from "zod";
import { verifyPassword } from "../auth/password.js";
import {
  SESSION_COOKIE,
  createSession,
  destroySession,
  purgeExpiredSessions,
} from "../auth/sessions.js";
import { LoginThrottle } from "../auth/throttle.js";
import { ADMIN_PASSWORD_HASH, getSetting } from "../settings.js";
import type { AppDeps } from "../app.js";

const loginBody = z.object({ password: z.string().min(1) });

export function registerAuthRoutes(app: FastifyInstance, { db, config }: AppDeps): void {
  const throttle = new LoginThrottle();

  app.post("/api/auth/login", async (request, reply) => {
    const ip = request.ip;

    // Insistir durante el bloqueo también penaliza: si no, un atacante espaciaría
    // los intentos justo por encima del bloqueo mínimo y nunca escalaría.
    if (throttle.retryAfterMs(ip) > 0) {
      // Se informa de la espera **ya extendida** por este intento, no de la anterior.
      return tooManyRequests(reply, throttle.fail(ip));
    }

    const parsed = loginBody.safeParse(request.body);
    if (!parsed.success) return reply.code(400).send({ error: "falta la contraseña" });

    const hash = getSetting(db, ADMIN_PASSWORD_HASH);
    if (!hash) {
      // Al revés que jaso-rc con su UI: aquí no hay nada que configurar desde dentro,
      // así que fallar cerrado no deja a nadie fuera de forma irrecuperable.
      return reply.code(409).send({
        error: "no hay contraseña de administrador. Ejecuta: npm run admin:password -w @jaso-panel/server",
      });
    }

    if (!(await verifyPassword(parsed.data.password, hash))) {
      const retryAfter = throttle.fail(ip);
      request.log.warn({ ip }, "login fallido");
      if (retryAfter > 0) return tooManyRequests(reply, retryAfter);
      return reply.code(401).send({ error: "contraseña incorrecta" });
    }

    throttle.succeed(ip);
    purgeExpiredSessions(db);

    const sessionId = createSession(db, config.sessionTtlMs);
    reply.setCookie(SESSION_COOKIE, sessionId, {
      httpOnly: true,
      sameSite: "lax",
      secure: config.secureCookies,
      path: "/",
      maxAge: Math.floor(config.sessionTtlMs / 1000),
    });
    request.log.info({ ip }, "login correcto");
    return reply.send({ ok: true });
  });

  app.post("/api/auth/logout", async (request, reply) => {
    const sessionId = request.cookies[SESSION_COOKIE];
    if (sessionId) destroySession(db, sessionId);
    reply.clearCookie(SESSION_COOKIE, { path: "/" });
    return reply.send({ ok: true });
  });

  app.get("/api/auth/me", { preHandler: app.requireAdmin }, async (_request, reply) => {
    return reply.send({ authenticated: true });
  });
}

function tooManyRequests(reply: FastifyReply, waitMs: number) {
  const seconds = Math.ceil(waitMs / 1000);
  return reply
    .code(429)
    .header("Retry-After", String(seconds))
    .send({ error: `demasiados intentos, espera ${seconds} s` });
}
