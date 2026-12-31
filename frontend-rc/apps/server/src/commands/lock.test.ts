import type { DeviceRef } from "@jaso-panel/shared";
import { describe, expect, it } from "vitest";
import { DeviceLock } from "./lock.js";

const proyector: DeviceRef = { serverId: "s1", deviceId: "proy" };
const luz: DeviceRef = { serverId: "s1", deviceId: "luz" };

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

describe("DeviceLock", () => {
  it("serializa los comandos del mismo equipo", async () => {
    const lock = new DeviceLock();
    const traza: string[] = [];

    const tarea = (nombre: string, ms: number) => async () => {
      traza.push(`inicio ${nombre}`);
      await sleep(ms);
      traza.push(`fin ${nombre}`);
    };

    // Una ráfaga de clics no debe solapar dos comandos sobre el mismo socket.
    await Promise.all([
      lock.run(proyector, tarea("a", 20)),
      lock.run(proyector, tarea("b", 1)),
      lock.run(proyector, tarea("c", 1)),
    ]);

    expect(traza).toEqual(["inicio a", "fin a", "inicio b", "fin b", "inicio c", "fin c"]);
  });

  it("no serializa equipos distintos", async () => {
    const lock = new DeviceLock();
    const traza: string[] = [];

    await Promise.all([
      lock.run(proyector, async () => {
        await sleep(20);
        traza.push("proyector");
      }),
      lock.run(luz, async () => {
        traza.push("luz");
      }),
    ]);

    expect(traza).toEqual(["luz", "proyector"]);
  });

  it("un comando fallido no envenena la cola del equipo", async () => {
    const lock = new DeviceLock();

    const fallo = lock.run(proyector, () => Promise.reject(new Error("el equipo no responde")));
    await expect(fallo).rejects.toThrow("el equipo no responde");

    await expect(lock.run(proyector, () => Promise.resolve("ok"))).resolves.toBe("ok");
  });

  it("suelta el equipo cuando la cola se vacía", async () => {
    const lock = new DeviceLock();
    expect(lock.isBusy(proyector)).toBe(false);

    const enVuelo = lock.run(proyector, () => sleep(10));
    expect(lock.isBusy(proyector)).toBe(true);

    await enVuelo;
    await sleep(0); // la limpieza ocurre en un microtask posterior
    expect(lock.isBusy(proyector)).toBe(false);
  });

  it("propaga el resultado de cada tarea a quien la encoló", async () => {
    const lock = new DeviceLock();
    const resultados = await Promise.all([
      lock.run(proyector, async () => 1),
      lock.run(proyector, async () => 2),
    ]);
    expect(resultados).toEqual([1, 2]);
  });

  it("anuncia ocupado al empezar y libre al vaciarse la cola, una vez cada uno", async () => {
    const lock = new DeviceLock();
    const eventos: string[] = [];
    lock.onBusyChange((ref, busy) => eventos.push(`${ref.deviceId} ${busy}`));

    // Una ráfaga de tres clics: un solo «ocupado» al principio, un solo «libre» al final.
    // Las otras diecinueve tablets no deben ver parpadear el botón entre comando y comando.
    await Promise.all([
      lock.run(proyector, () => sleep(10)),
      lock.run(proyector, () => sleep(1)),
      lock.run(proyector, () => sleep(1)),
    ]);

    expect(eventos).toEqual(["proy true", "proy false"]);
  });

  it("un comando fallido también suelta el «ocupado»", async () => {
    const lock = new DeviceLock();
    const eventos: string[] = [];
    lock.onBusyChange((ref, busy) => eventos.push(`${ref.deviceId} ${busy}`));

    await expect(lock.run(proyector, () => Promise.reject(new Error("caído")))).rejects.toThrow();
    await sleep(0);

    // Un equipo que no respondió no puede quedarse marcado como ocupado para siempre.
    expect(eventos).toEqual(["proy true", "proy false"]);
  });

  it("busyRefs enumera lo que hay en vuelo, para la tablet que llega tarde", async () => {
    const lock = new DeviceLock();
    expect(lock.busyRefs()).toEqual([]);

    const proy = lock.run(proyector, () => sleep(10));
    const otraLuz = lock.run(luz, () => sleep(50));
    expect(lock.busyRefs().map((r) => r.deviceId).sort()).toEqual(["luz", "proy"]);

    await proy;
    await sleep(0);
    expect(lock.busyRefs().map((r) => r.deviceId)).toEqual(["luz"]);

    await otraLuz;
    await sleep(0);
    expect(lock.busyRefs()).toEqual([]);
  });

  it("la baja deja de recibir avisos", async () => {
    const lock = new DeviceLock();
    const eventos: string[] = [];
    const baja = lock.onBusyChange(() => eventos.push("x"));
    baja();

    await lock.run(proyector, () => sleep(1));
    await sleep(0);
    expect(eventos).toEqual([]);
  });
});
