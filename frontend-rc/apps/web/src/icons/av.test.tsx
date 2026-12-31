import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { buttonIcon, titleIcon } from "./auto.js";
import { ICON_THEMES } from "./iconos.js";
import { AV_ICONS, AvIcon, avIconIds, hasAvIcon } from "./av.js";

describe("biblioteca de iconos AV", () => {
  it("expone el proyector, la pantalla y el altavoz por su id", () => {
    for (const id of ["projector", "screen", "speaker"]) {
      expect(hasAvIcon(id)).toBe(true);
    }
    expect(avIconIds()).toEqual(Object.keys(AV_ICONS));
    expect(avIconIds().length).toBeGreaterThanOrEqual(15);
  });

  it("cada id del registro se renderiza como un <svg> con contenido", () => {
    for (const id of avIconIds()) {
      const { container, unmount } = render(<AvIcon id={id} />);
      const svg = container.querySelector("svg");
      expect(svg, id).not.toBeNull();
      // Hereda el color del elemento: no pinta un color propio.
      expect(svg!.getAttribute("stroke")).toBe("currentColor");
      expect(svg!.childElementCount).toBeGreaterThan(0);
      unmount();
    }
  });

  it("un id desconocido pinta un marcador, no un hueco vacío", () => {
    expect(hasAvIcon("no-existe")).toBe(false);
    const { container } = render(<AvIcon id="no-existe" />);
    const svg = container.querySelector("svg");
    expect(svg).not.toBeNull();
    expect(svg!.childElementCount).toBeGreaterThan(0);
  });

  it("con title es accesible; sin title es decorativo", () => {
    const conTitulo = render(<AvIcon id="projector" title="Proyector" />);
    expect(conTitulo.container.querySelector("svg")!.getAttribute("role")).toBe("img");
    expect(conTitulo.container.querySelector("title")!.textContent).toBe("Proyector");

    const decorativo = render(<AvIcon id="projector" />);
    expect(decorativo.container.querySelector("svg")!.getAttribute("aria-hidden")).toBe("true");
  });
});

describe("iconos de la botonera", () => {
  it("están todos, sin repetir id, y se dibujan con la fuente y no con el emoji del sistema", () => {
    const all = ICON_THEMES.flatMap(([, icons]) => icons);
    expect(all.length).toBeGreaterThan(400);
    const { container } = render(<AvIcon id="🎬" />);
    expect(container.querySelector("text")!.textContent).toMatch(/[\ue000-\uf8ff]/);
    for (const id of all) expect(hasAvIcon(id)).toBe(true);
  });

  it("los que se ponen solos existen, y mandan el nombre y lo que hace", () => {
    expect([buttonIcon("Portátil", "input_hdmi1"), buttonIcon("HDMI 1", "input_hdmi1"), buttonIcon("Encender", "power_on"), buttonIcon("Silenciar micro", "mute_on"), buttonIcon("Preset 1", "preset_1"), buttonIcon("Atril", "out1_in3"), buttonIcon("Mostrar imagen", "blank1_off")]).toEqual(["laptop", "source", "power", "mute", undefined, "source", "👁"]);
    expect([titleIcon("Luces"), titleIcon("Equipo raro", "pjlink"), titleIcon("Aula 3")]).toEqual(["light", "projector", undefined]);
    for (const name of ["PC sala", "Grabación", "Streaming", "Música", "Vídeo", "Internet", "Teams", "Reunión", "Presentación", "Noche"]) expect(hasAvIcon(titleIcon(name)!), name).toBe(true);
  });
});
