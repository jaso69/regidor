import { LAYOUT_SCHEMA_VERSION, type Layout } from "@jaso-panel/shared";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

// Se simula la capa de API: el editor solo debe pintar el lienzo y su inspector.
vi.mock("../api/editor.js", () => ({
  layouts: {
    get: vi.fn(),
    validation: vi.fn(),
    save: vi.fn(),
  },
  servers: { list: vi.fn(), devices: vi.fn() },
  assets: { list: vi.fn() },
}));
import { assets, layouts, servers } from "../api/editor.js";
import { LayoutEditor } from "./LayoutEditor.js";

const layout: Layout = {
  schemaVersion: LAYOUT_SCHEMA_VERSION,
  name: "Aula 3",
  pages: [
    {
      id: "p1",
      title: "Principal",
      columns: 6,
      canvas: { w: 1280, h: 800 },
      widgets: [{ id: "lb1", kind: "label", text: "Bienvenido", x: 100, y: 100, w: 200, h: 60 }],
    },
  ],
};

function renderEditor() {
  vi.mocked(layouts.get).mockResolvedValue({ id: "L1", name: "Aula 3", createdAt: 0, updatedAt: 0, layout });
  vi.mocked(layouts.validation).mockResolvedValue({ problems: [], unverifiedServers: [] });
  vi.mocked(servers.list).mockResolvedValue([]);
  vi.mocked(assets.list).mockResolvedValue([]);

  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/layouts/L1"]}>
        <Routes>
          <Route path="/layouts/:id" element={<LayoutEditor />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(cleanup);

describe("LayoutEditor — lienzo (P6.3)", () => {
  it("monta el lienzo, pinta el elemento y ofrece la paleta de añadir", async () => {
    renderEditor();

    // Carga async: aparece el nombre del layout y el elemento del lienzo.
    expect(await screen.findByDisplayValue("Aula 3")).toBeTruthy();
    expect(screen.getByText("Bienvenido")).toBeTruthy();
    // Sin selección, la paleta de añadir está visible.
    expect(screen.getByText("+ Etiqueta")).toBeTruthy();
  });

  it("seleccionar un elemento abre su inspector con posición y binding", async () => {
    renderEditor();
    const element = await screen.findByText("Bienvenido");

    fireEvent.pointerDown(element);

    // El inspector reemplaza la paleta: aparece la posición y la sección de función asociada.
    expect(await screen.findByText("Posición")).toBeTruthy();
    expect(screen.getByText("Función asociada")).toBeTruthy();
    // La etiqueta es presentacional y sin binding: se anuncia como decorativa.
    expect(screen.getByText("Sin función: es decorativo.")).toBeTruthy();
  });
});
