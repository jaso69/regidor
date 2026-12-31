import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { tabletBaseUrls } from "../editor/ConnectTablet.js";
import { Runtime } from "./Runtime.js";

vi.mock("./useDeviceStatus.js", () => ({ useDeviceStatus: () => ({ snapshots: new Map(), connected: true }) }));

const KEY = "jaso-panel.credential";
let codes: string[];
let valid: Set<string>;

beforeEach(() => {
  localStorage.clear();
  codes = [];
  valid = new Set(["ABCD2345"]);
  const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
    if (path === "/api/panel/pair") {
      const { code } = JSON.parse(String(init.body)) as { code: string };
      codes.push(code);
      return valid.delete(code) ? json(200, { credential: "nueva" }) : json(401, { error: "código no válido o caducado" });
    }
    return json(200, {
      panel: { id: "p", name: "Aula" },
      layout: { schemaVersion: 2, name: "Mando del aula", pages: [{ id: "1", title: "P", columns: 6, widgets: [] }] },
      brokenWidgets: [],
      capabilities: {},
    });
  });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const open = (path: string) => {
  window.history.replaceState(null, "", path);
  render(
    <StrictMode>
      <QueryClientProvider client={new QueryClient()}>
        <Runtime />
      </QueryClientProvider>
    </StrictMode>,
  );
};

it("con el QR se conecta sola, gasta el código una vez y lo quita de la dirección", async () => {
  open("/p#ABCD2345");
  await screen.findByText("Mando del aula");
  expect(codes).toEqual(["ABCD2345"]);
  expect(localStorage.getItem(KEY)).toBe("nueva");
  expect(window.location.href).not.toContain("#");
});

it("un código gastado lo dice y deja escribir otro", async () => {
  open("/p#ZZZZ9999");
  await screen.findByText(/ya se ha usado o ha caducado/);
  expect(screen.getByRole("button", { name: "Conectar" })).toBeTruthy();
});

it("un QR nuevo sustituye la conexión anterior; uno que no vale no la estropea", async () => {
  localStorage.setItem(KEY, "vieja");
  open("/p#ZZZZ9999");
  await screen.findByText("Mando del aula");
  expect(localStorage.getItem(KEY)).toBe("vieja");

  window.location.hash = "ABCD2345";
  await waitFor(() => expect(localStorage.getItem(KEY)).toBe("nueva"));
  await screen.findByText("Mando del aula");
});

it("a la tablet se le da la dirección de la red, no la de dentro del equipo", () => {
  const info = { addresses: ["10.0.0.5", "192.168.1.9"], port: 80 };
  expect(tabletBaseUrls({ hostname: "127.0.0.1", origin: "http://127.0.0.1" }, info)).toEqual(["http://10.0.0.5", "http://192.168.1.9"]);
  expect(tabletBaseUrls({ hostname: "127.0.0.1", origin: "http://127.0.0.1" }, { ...info, port: 8090 })[0]).toBe("http://10.0.0.5:8090");
  expect(tabletBaseUrls({ hostname: "10.0.0.5", origin: "http://10.0.0.5" }, info)).toEqual(["http://10.0.0.5"]);
  expect(tabletBaseUrls({ hostname: "localhost", origin: "http://localhost" })).toEqual([]);
});

it("en un Android ofrece la aplicación sin gastar el código, y deja seguir en el navegador", async () => {
  const pairing = fetch;
  vi.stubGlobal("fetch", async (path: string, init: RequestInit) => (path === "/regidor.apk" ? new Response(null) : pairing(path, init)));
  vi.spyOn(navigator, "userAgent", "get").mockReturnValue("Mozilla/5.0 (Linux; Android 14) Chrome/140");
  open("/p#ABCD2345");
  const link = await screen.findByRole("link", { name: "Abrir en la aplicación" });
  expect(link.getAttribute("href")).toBe(`regidor://conectar?dir=${encodeURIComponent(window.location.host)}&codigo=ABCD2345`);
  expect(codes).toEqual([]);
  expect(window.location.hash).toBe("#ABCD2345");
  screen.getByRole("button", { name: /en el navegador/ }).click();
  await screen.findByText("Mando del aula");
  expect(codes).toEqual(["ABCD2345"]);
  expect(window.location.hash).toBe("");
  vi.restoreAllMocks();
});
