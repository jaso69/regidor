import type { FastifyInstance } from "fastify";
import { z } from "zod";
import { referencedAssetIds } from "../assets/repo.js";
import type { AppDeps } from "../app.js";

const idParams = z.object({ id: z.string().min(1) });
const uploadQuery = z.object({ name: z.string().min(1).max(200).optional() });

/** Tipos de imagen que se aceptan, con la extensión para el nombre por defecto. */
const ALLOWED_TYPES = new Map<string, string>([
  ["image/png", "png"],
  ["image/jpeg", "jpg"],
  ["image/webp", "webp"],
  ["image/gif", "gif"],
  ["image/svg+xml", "svg"],
]);

/** Tope de tamaño por imagen. Override por env sin tocar `Config` (es un límite de borde, no de dominio). */
export const MAX_ASSET_BYTES = Math.max(
  1,
  Number(process.env["JASO_PANEL_MAX_ASSET_MB"] ?? 5) * 1_000_000,
);

export function registerAssetRoutes(app: FastifyInstance, { assets, layouts }: AppDeps): void {
  const admin = { preHandler: app.requireAdmin };

  // El cuerpo de una subida es binario, no JSON. Se buferiza con un tope propio: el límite
  // global de Fastify (1 MB) dejaría fuera casi cualquier imagen.
  app.addContentTypeParser(
    [...ALLOWED_TYPES.keys()],
    { parseAs: "buffer", bodyLimit: MAX_ASSET_BYTES },
    (_request, body, done) => done(null, body),
  );

  app.get("/api/assets", admin, async () => ({ assets: assets.list() }));

  app.post("/api/assets", admin, async (request, reply) => {
    const mime = baseType(request.headers["content-type"]);
    if (!mime || !ALLOWED_TYPES.has(mime)) {
      return reply.code(415).send({ error: "tipo de imagen no admitido" });
    }

    const body = request.body;
    if (!Buffer.isBuffer(body) || body.length === 0) {
      return reply.code(400).send({ error: "cuerpo vacío" });
    }

    const { name } = uploadQuery.parse(request.query);
    const asset = assets.create({ name: name ?? `imagen.${ALLOWED_TYPES.get(mime)}`, mime, data: body });
    return reply.code(201).send(asset);
  });

  /**
   * Servir la imagen es **público**: un `<img src="/api/assets/:id">` de la tablet no puede
   * adjuntar su credencial Bearer, y una imagen de fondo no es un secreto. La frontera que
   * importa —qué comandos ejecuta un panel— no pasa por aquí. Subir/listar/borrar sí son admin.
   */
  app.get("/api/assets/:id", async (request, reply) => {
    const { id } = idParams.parse(request.params);
    const asset = assets.get(id);
    const data = asset && assets.read(id);
    if (!asset || !data) return reply.code(404).send({ error: "asset no encontrado" });

    return reply
      .header("Content-Type", asset.mime)
      // Un SVG subido podría llevar script; con estas cabeceras no se ejecuta ni aunque se
      // navegue directo a él. `nosniff` impide además que el navegador reinterprete el tipo.
      .header("X-Content-Type-Options", "nosniff")
      .header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
      // El contenido es su propio hash (ver dedup): un id nunca cambia de bytes.
      .header("Cache-Control", "public, max-age=31536000, immutable")
      .send(data);
  });

  app.delete("/api/assets/:id", admin, async (request, reply) => {
    const { id } = idParams.parse(request.params);
    return assets.delete(id) ? reply.code(204).send() : reply.code(404).send({ error: "asset no encontrado" });
  });

  // Recogida de huérfanos bajo demanda (el editor la puede llamar tras limpiar un layout).
  app.post("/api/assets/gc", admin, async () => {
    const removed = assets.collectGarbage(referencedAssetIds(layouts));
    return { removed };
  });
}

/** Quita el `; charset=…` del Content-Type y normaliza a minúsculas. */
function baseType(header: string | undefined): string | undefined {
  if (!header) return undefined;
  return header.split(";")[0]!.trim().toLowerCase();
}
