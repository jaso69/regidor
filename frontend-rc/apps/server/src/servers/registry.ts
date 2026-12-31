import type { DeviceView } from "@jaso-panel/shared";
import { JasoRcClient } from "../jasorc/client.js";
import type { ServerRepo } from "./repo.js";

/**
 * El integrador puede dar de alta un equipo sin reiniciar jaso-rc (§6.4), así que una lista
 * de equipos cacheada para siempre acabaría mintiendo. Treinta segundos es suficiente para
 * ahorrar la petición en cada pulsación y poco para que un alta tarde en aparecer.
 */
const DEVICE_CACHE_TTL_MS = 30_000;

interface CacheEntry {
  devices: DeviceView[];
  fetchedAt: number;
  /** Petición en vuelo. Diez paneles pidiendo a la vez hacen **una** llamada, no diez. */
  inFlight?: Promise<DeviceView[]>;
}

/**
 * Pool de clientes de jaso-rc, uno por instancia, y caché de sus equipos.
 * Es el único sitio del servidor donde se descifra un token.
 */
export class ServerRegistry {
  private clients = new Map<string, JasoRcClient>();
  private cache = new Map<string, CacheEntry>();

  constructor(private readonly repo: ServerRepo) {}

  client(serverId: string): JasoRcClient {
    const existing = this.clients.get(serverId);
    if (existing) return existing;

    const secrets = this.repo.secrets(serverId);
    if (!secrets) throw new Error(`servidor desconocido: ${serverId}`);

    const view = this.repo.get(serverId)!;
    const client = new JasoRcClient({
      baseUrl: view.baseUrl,
      token: secrets.token,
      caCert: secrets.caCert,
      insecureSkipVerify: secrets.insecure,
    });
    this.clients.set(serverId, client);
    return client;
  }

  /** Tras editar o borrar un servidor, su cliente y su caché dejan de ser válidos. */
  invalidate(serverId: string): void {
    void this.clients.get(serverId)?.close();
    this.clients.delete(serverId);
    this.cache.delete(serverId);
  }

  async devices(serverId: string, opts: { force?: boolean } = {}): Promise<DeviceView[]> {
    const now = Date.now();
    const entry = this.cache.get(serverId);

    if (entry?.inFlight) return entry.inFlight;
    if (!opts.force && entry && now - entry.fetchedAt < DEVICE_CACHE_TTL_MS) return entry.devices;

    const inFlight = this.client(serverId)
      .listDevices()
      .then((devices) => {
        this.cache.set(serverId, { devices, fetchedAt: Date.now() });
        return devices;
      })
      .catch((err: unknown) => {
        // Un fallo no debe dejar la entrada en vuelo para siempre. Si había datos previos,
        // se conservan: es mejor una lista de hace un minuto que una pantalla en blanco.
        if (entry) this.cache.set(serverId, { devices: entry.devices, fetchedAt: entry.fetchedAt });
        else this.cache.delete(serverId);
        throw err;
      });

    this.cache.set(serverId, {
      devices: entry?.devices ?? [],
      fetchedAt: entry?.fetchedAt ?? 0,
      inFlight,
    });
    return inFlight;
  }

  /** `undefined` si el equipo ya no existe: el layout que lo referencie está roto. */
  async device(serverId: string, deviceId: string): Promise<DeviceView | undefined> {
    const devices = await this.devices(serverId);
    return devices.find((d) => d.id === deviceId);
  }

  async closeAll(): Promise<void> {
    await Promise.all([...this.clients.values()].map((c) => c.close()));
    this.clients.clear();
    this.cache.clear();
  }
}
