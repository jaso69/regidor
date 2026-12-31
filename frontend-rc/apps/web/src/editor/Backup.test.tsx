import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Backup } from "./system.js";

const summary = { creada: Date.UTC(2026, 11, 31, 12), equipos: 1, mandos: ["Sala"], tablets: ["Pared", "Mesa"], soloEquipos: false };

function show(...answers: [number, unknown][]) {
  const send = vi.fn();
  for (const [status, body] of answers) send.mockResolvedValueOnce(new Response(JSON.stringify(body), { status }));
  vi.stubGlobal("fetch", send);
  render(<QueryClientProvider client={new QueryClient()}><Backup /></QueryClientProvider>);
  return send;
}
const choose = () => act(async () => void fireEvent.change(screen.getByLabelText("Fichero de la copia"), { target: { files: [new File(["x"], "sala.copia")] } }));
const press = (name: string) => act(async () => void fireEvent.click(screen.getByRole("button", { name })));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("recuperar una copia", () => {
  it("dice lo que trae y no sustituye nada hasta que se confirma", async () => {
    const send = show([200, summary], [200, summary]);
    await choose();
    expect(send.mock.calls.map((c) => c[0])).toEqual(["/api/backup?probar=1"]);
    expect(screen.getByText("1 equipo, 1 mando (Sala) y 2 tablets (Pared, Mesa).")).toBeTruthy();
    await press("Sustituir y recuperar");
    expect(send.mock.calls.map((c) => c[0])).toEqual(["/api/backup?probar=1", "/api/backup"]);
    expect(screen.getByRole("status").textContent).toBe("Copia recuperada.");
  });

  it("cancelar no manda nada", async () => {
    const send = show([200, summary]);
    await choose();
    await press("Cancelar");
    expect(send).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "Recuperar una copia" })).toBeTruthy();
  });

  it("un fichero que no es una copia lo dice", async () => {
    show([400, { error: "El fichero no es una copia de Regidor." }]);
    await choose();
    expect(screen.getByRole("status").textContent).toBe("El fichero no es una copia de Regidor.");
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });
});
