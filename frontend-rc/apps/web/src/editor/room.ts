import { useQuery } from "@tanstack/react-query";
import { servers } from "../api/editor.js";
import type { RoomDevice } from "./generate.js";

/** Los equipos de todos los servidores. Uno que no responda no impide trabajar con los demás. */
export function useRoomDevices() {
  return useQuery({
    queryKey: ["room-devices"],
    queryFn: async () => {
      const list = await servers.list();
      const results = await Promise.allSettled(
        // Sin la caché del servidor: puede que se acaben de añadir en la otra pestaña.
        list.map(async (s) => (await servers.devices(s.id, true)).map((device): RoomDevice => ({ serverId: s.id, device }))),
      );
      return {
        devices: results.flatMap((r) => (r.status === "fulfilled" ? r.value : [])),
        failed: results.some((r) => r.status === "rejected"),
        servers: list.map(({ id, name }) => ({ id, name })),
        known: list.map((s) => s.id),
        answered: list.filter((_, i) => results[i]!.status === "fulfilled").map((s) => s.id),
      };
    },
    refetchOnMount: "always",
  });
}
