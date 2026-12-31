import { refKey, type DeviceRef } from "@jaso-panel/shared";

/** Se le avisa cuando un equipo pasa a ocupado (`true`) o vuelve a estar libre (`false`). */
export type BusyListener = (ref: DeviceRef, busy: boolean) => void;

/**
 * Serializa los comandos por equipo: uno en vuelo, el resto en cola.
 *
 * Los drivers de jaso-rc ya serializan el acceso al equipo, y una ráfaga de clics encola
 * comandos sobre un socket único (§6.3). El candado vive aquí, en el servidor, y no en
 * cada tablet: veinte paneles pulsando el mismo botón son veinte clientes distintos, y
 * ninguno puede saber lo que están haciendo los otros diecinueve. Por eso también es el
 * único sitio que puede avisar a las veinte de que el equipo está ocupado.
 */
export class DeviceLock {
  /** Cola por equipo. La promesa guardada nunca rechaza, solo marca «hay algo delante». */
  private chains = new Map<string, Promise<void>>();
  /** Los equipos ocupados ahora mismo, con su ref intacto para poder anunciarlos. */
  private busy = new Map<string, DeviceRef>();
  private listeners = new Set<BusyListener>();

  isBusy(ref: DeviceRef): boolean {
    return this.chains.has(refKey(ref));
  }

  /** Los equipos ocupados ahora mismo. Es lo que recibe una tablet que llega tarde. */
  busyRefs(): DeviceRef[] {
    return [...this.busy.values()];
  }

  /** Devuelve la baja. Suscribirse dos veces con la misma función es inofensivo. */
  onBusyChange(listener: BusyListener): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  run<T>(ref: DeviceRef, task: () => Promise<T>): Promise<T> {
    const key = refKey(ref);
    const previous = this.chains.get(key) ?? Promise.resolve();
    // El equipo pasa a ocupado con el primero de la ráfaga; los que se encolan detrás ya lo
    // encontraron ocupado y no reanuncian nada.
    if (!this.chains.has(key)) {
      this.busy.set(key, ref);
      this.emit(ref, true);
    }

    const result = previous.then(task);
    // Un comando que falla no debe envenenar la cola del equipo: el siguiente se ejecuta.
    const tail = result.then(
      () => undefined,
      () => undefined,
    );
    this.chains.set(key, tail);

    void tail.then(() => {
      // Solo lo suelta el último de la cola. Si otro encadenó detrás, `chains` ya apunta a él.
      if (this.chains.get(key) === tail) {
        this.chains.delete(key);
        this.busy.delete(key);
        this.emit(ref, false);
      }
    });

    return result;
  }

  private emit(ref: DeviceRef, busy: boolean): void {
    for (const listener of [...this.listeners]) listener(ref, busy);
  }
}
