import { JASO_RC_ERROR_MESSAGES, type JasoRcErrorKind } from "@jaso-panel/shared";

export class JasoRcError extends Error {
  readonly kind: JasoRcErrorKind;
  readonly status: number | undefined;
  /** Mensaje tal cual lo dio jaso-rc, en castellano. Útil en el log, no en la UI. */
  readonly detail: string | undefined;

  constructor(kind: JasoRcErrorKind, opts: { status?: number; detail?: string; cause?: unknown } = {}) {
    super(JASO_RC_ERROR_MESSAGES[kind], { cause: opts.cause });
    this.name = "JasoRcError";
    this.kind = kind;
    this.status = opts.status;
    this.detail = opts.detail;
  }

  /** Un equipo caído no es culpa nuestra ni del servidor: reintentar tiene sentido. */
  get retryable(): boolean {
    return this.kind === "device_error" || this.kind === "unreachable";
  }
}

/**
 * Traduce una respuesta de jaso-rc a un error tipado. La sutileza que da nombre a esta
 * función son los **dos 403 distintos** (§3.3, §5):
 *
 *   - `allow_cidrs` rechaza la IP  → 403 **texto plano** `origen no autorizado`
 *   - el token es `readonly`       → 403 **JSON** `{"error": "token de solo lectura: …"}`
 *
 * Significan cosas opuestas —un problema de red frente a un problema de permisos— y la
 * única forma de distinguirlos es mirar el `Content-Type`. Hacer `res.json()` a ciegas
 * sobre el primero, además, revienta.
 */
export function errorFromResponse(status: number, contentType: string, body: string): JasoRcError {
  const isJson = contentType.includes("json");
  const detail = isJson ? parseErrorField(body) : body.trim();

  switch (status) {
    case 401:
      return new JasoRcError("unauthorized", { status, detail });
    case 403:
      return new JasoRcError(isJson ? "readonly" : "forbidden_network", { status, detail });
    case 404:
      return new JasoRcError("not_found", { status, detail });
    case 400:
      return new JasoRcError("bad_request", { status, detail });
    case 405:
      return new JasoRcError("method_not_allowed", { status, detail });
    case 502:
      // jaso-rc está bien; el **equipo** no responde. También lo da un comando no configurado.
      return new JasoRcError("device_error", { status, detail });
    default:
      return new JasoRcError("server_error", { status, detail });
  }
}

function parseErrorField(body: string): string | undefined {
  try {
    const parsed: unknown = JSON.parse(body);
    if (parsed !== null && typeof parsed === "object" && "error" in parsed) {
      return String((parsed as { error: unknown }).error);
    }
  } catch {
    // Un JSON que no parsea es tan poco informativo como un cuerpo vacío.
  }
  return undefined;
}
