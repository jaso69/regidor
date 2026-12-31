import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { LAYOUT_SCHEMA_VERSION, type Layout } from "@jaso-panel/shared";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { makeHarness, type Harness } from "../testing/harness.js";

// Un PNG mínimo válido (1×1, transparente). Sirve de cuerpo binario real.
const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
  "base64",
);

let dataDir: string;
let h: Harness;

beforeEach(async () => {
  dataDir = mkdtempSync(join(tmpdir(), "jaso-assets-"));
  h = await makeHarness(undefined, { dataDir });
});

afterEach(async () => {
  await h.close();
  rmSync(dataDir, { recursive: true, force: true });
});

function upload(data: Buffer, contentType: string, name?: string) {
  return h.app.inject({
    method: "POST",
    url: name ? `/api/assets?name=${encodeURIComponent(name)}` : "/api/assets",
    headers: { cookie: h.cookie, "content-type": contentType },
    payload: data,
  });
}

describe("subida", () => {
  it("guarda una imagen y devuelve sus metadatos, sin sesión no deja", async () => {
    const sinSesion = await h.app.inject({
      method: "POST",
      url: "/api/assets",
      headers: { "content-type": "image/png" },
      payload: PNG,
    });
    expect(sinSesion.statusCode).toBe(401);

    const res = await upload(PNG, "image/png", "logo.png");
    expect(res.statusCode).toBe(201);
    const asset = res.json();
    expect(asset).toMatchObject({ name: "logo.png", mime: "image/png", bytes: PNG.length });
    expect(asset.id).toBeTruthy();
    expect(asset.sha256).toHaveLength(64);
  });

  it("rechaza un tipo no admitido", async () => {
    const res = await upload(Buffer.from("hola"), "text/plain");
    // Fastify no tiene parser para text/plain aquí, así que ni siquiera llega al handler.
    expect([415, 400]).toContain(res.statusCode);
  });

  it("rechaza un cuerpo vacío", async () => {
    const res = await upload(Buffer.alloc(0), "image/png");
    expect(res.statusCode).toBe(400);
  });

  it("deduplica por contenido: la misma imagen dos veces es un solo asset", async () => {
    const a = (await upload(PNG, "image/png")).json();
    const b = (await upload(PNG, "image/png")).json();
    expect(b.id).toBe(a.id);

    const list = (await h.app.inject({ method: "GET", url: "/api/assets", headers: { cookie: h.cookie } })).json();
    expect(list.assets).toHaveLength(1);
  });
});

describe("servido", () => {
  it("sirve los bytes en abierto, con cabeceras de endurecimiento", async () => {
    const asset = (await upload(PNG, "image/png")).json();

    // Público: sin cookie ni credencial. Un <img src> de la tablet no puede autenticarse.
    const res = await h.app.inject({ method: "GET", url: `/api/assets/${asset.id}` });
    expect(res.statusCode).toBe(200);
    expect(res.headers["content-type"]).toBe("image/png");
    expect(res.headers["x-content-type-options"]).toBe("nosniff");
    expect(res.headers["content-security-policy"]).toContain("sandbox");
    expect(res.rawPayload.equals(PNG)).toBe(true);
  });

  it("404 para un asset que no existe", async () => {
    const res = await h.app.inject({ method: "GET", url: "/api/assets/nope" });
    expect(res.statusCode).toBe(404);
  });
});

describe("borrado y recogida de huérfanos", () => {
  it("borra un asset", async () => {
    const asset = (await upload(PNG, "image/png")).json();
    const del = await h.app.inject({ method: "DELETE", url: `/api/assets/${asset.id}`, headers: { cookie: h.cookie } });
    expect(del.statusCode).toBe(204);
    expect((await h.app.inject({ method: "GET", url: `/api/assets/${asset.id}` })).statusCode).toBe(404);
  });

  it("gc respeta la ventana de gracia y no borra un asset recién subido", async () => {
    await upload(PNG, "image/png");
    const res = await h.app.inject({ method: "POST", url: "/api/assets/gc", headers: { cookie: h.cookie } });
    expect(res.statusCode).toBe(200);
    // Recién subido y sin layout que lo use, pero dentro de la gracia: no se toca.
    expect(res.json().removed).toBe(0);
    const list = (await h.app.inject({ method: "GET", url: "/api/assets", headers: { cookie: h.cookie } })).json();
    expect(list.assets).toHaveLength(1);
  });

  it("un asset referenciado por un layout no se recoge; assetIdsOf lo protege", async () => {
    const asset = (await upload(PNG, "image/png")).json();

    const layout: Layout = {
      schemaVersion: LAYOUT_SCHEMA_VERSION,
      name: "Con fondo",
      pages: [
        {
          id: "p1",
          title: "Principal",
          columns: 6,
          canvas: { w: 1280, h: 800 },
          background: { kind: "image", assetId: asset.id, fit: "cover" },
          widgets: [],
        },
      ],
    };
    const created = await h.app.inject({ method: "POST", url: "/api/layouts", headers: { cookie: h.cookie }, payload: layout });
    expect(created.statusCode).toBe(201);

    // Forzamos la recogida con gracia cero vía el repo, para no depender del reloj: el asset
    // está referenciado, así que aunque no haya gracia, sobrevive.
    const { referencedAssetIds } = await import("../assets/repo.js");
    const removed = h.assets.collectGarbage(referencedAssetIds(h.layouts), 0);
    expect(removed).toBe(0);
    expect(h.assets.get(asset.id)).toBeDefined();
  });
});
