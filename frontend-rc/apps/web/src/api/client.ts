export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    /** Tipo del error de jaso-rc, cuando el fallo viene de un equipo. */
    readonly kind?: string,
    readonly retryable?: boolean,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

interface RequestOptions {
  method?: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  body?: unknown;
  /** Credencial del panel. El editor no la usa: va por cookie de sesión. */
  credential?: string | null;
}

export async function api<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const response = await fetch(path, {
    method: opts.method ?? "GET",
    headers: {
      ...(opts.body !== undefined ? { "content-type": "application/json" } : {}),
      ...(opts.credential ? { authorization: `Bearer ${opts.credential}` } : {}),
    },
    ...(opts.body !== undefined ? { body: JSON.stringify(opts.body) } : {}),
  });

  if (response.status === 204) return undefined as T;

  // Nuestro servidor siempre responde JSON, pero un proxy mal configurado o una página de
  // error de infraestructura no. Parsear a ciegas convierte un 502 legible en un
  // "Unexpected token '<'" que no dice nada.
  const contentType = response.headers.get("content-type") ?? "";
  const body: unknown = contentType.includes("json") ? await response.json() : { error: await response.text() };

  if (!response.ok) {
    const err = body as { error?: string; kind?: string; retryable?: boolean };
    throw new ApiError(response.status, err.error ?? response.statusText, err.kind, err.retryable);
  }
  return body as T;
}
