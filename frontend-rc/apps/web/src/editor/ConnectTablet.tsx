import { useEffect, useMemo, useState } from "react";
import { encode } from "uqr";
import { baseUrlOf, useSystem } from "./system.js";

export interface Pairing {
  panelId: string;
  code: string;
  expiresAt: number;
  /** Cuándo se conectó la última vez, antes de pedir este código. */
  pairedAt: number | null;
}

const LOOPBACK = new Set(["localhost", "127.0.0.1", "[::1]"]);

/**
 * Desde dónde puede entrar una tablet. En el propio equipo la ventana está en 127.0.0.1, que a la
 * tablet no le sirve: hay que darle la dirección de la red. Desde otro ordenador, la de esta página
 * ya ha demostrado que se llega.
 */
export function tabletBaseUrls(location: { hostname: string; origin: string }, info?: { addresses: string[]; port: number }): string[] {
  if (!LOOPBACK.has(location.hostname)) return [location.origin];
  return (info?.addresses ?? []).map((a) => baseUrlOf(a, info!.port));
}

/** El QR y, para una tablet sin cámara, la dirección y el código. Se cierra solo al conectarse. */
export function ConnectTablet({
  pairing,
  connected,
  onRenew,
  onClose,
}: {
  pairing: Pairing;
  connected: boolean;
  onRenew: () => void;
  onClose: () => void;
}) {
  const info = useSystem();
  const [chosen, setChosen] = useState(0);
  const [expired, setExpired] = useState(false);

  useEffect(() => {
    const timer = setTimeout(() => setExpired(true), Math.max(0, pairing.expiresAt - Date.now()));
    return () => clearTimeout(timer);
  }, [pairing.expiresAt]);

  if (connected) {
    return (
      <div className="connect" role="status">
        <p className="done">✓ Tablet conectada</p>
        <button onClick={onClose}>Hecho</button>
      </div>
    );
  }
  if (expired) {
    return (
      <div className="connect" role="status">
        <p>El código ha caducado.</p>
        <button onClick={onRenew}>Sacar otro</button>
        <button onClick={onClose}>Cancelar</button>
      </div>
    );
  }
  if (info.isLoading) return <p className="muted">Cargando…</p>;

  const urls = tabletBaseUrls(window.location, info.data);
  const base = urls[chosen] ?? urls[0];
  if (!base) {
    return (
      <div className="connect" role="status">
        <p>Este equipo no está conectado a la red. Conéctalo a la misma red que la tablet y vuelve a probar.</p>
        <button onClick={() => void info.refetch()}>Volver a probar</button>
        <button onClick={onClose}>Cancelar</button>
      </div>
    );
  }

  return (
    <div className="connect">
      <Qr value={`${base}/p#${pairing.code}`} />
      <div className="steps">
        <p>Con la tablet en la misma red que este equipo, abre su cámara, apunta al código y toca el enlace que salga.</p>
        <p>Si es Android, ahí mismo se instala la aplicación, para verlo a pantalla completa.</p>
        <p className="muted small">
          ¿No tiene cámara? Escribe <strong>{base}/p</strong> en su navegador, o en la aplicación, y después este código:
        </p>
        <span className="code">{pairing.code}</span>
        {urls.length > 1 && (
          <label className="small muted">
            Este equipo está en varias redes. La de la tablet:{" "}
            <select value={chosen} onChange={(e) => setChosen(Number(e.target.value))}>
              {urls.map((u, i) => (
                <option key={u} value={i}>{u.replace("http://", "")}</option>
              ))}
            </select>
          </label>
        )}
        <p className="muted small">Vale 10 minutos y para una sola tablet.</p>
        <button onClick={onClose}>Cancelar</button>
      </div>
    </div>
  );
}

function Qr({ value }: { value: string }) {
  const { size, path } = useMemo(() => {
    // Cuatro módulos de margen: es lo que pide la norma para que se lea bien.
    const { data, size } = encode(value, { ecc: "M", border: 4 });
    let path = "";
    data.forEach((row, y) => row.forEach((dark, x) => { if (dark) path += `M${x} ${y}h1v1h-1z`; }));
    return { size, path };
  }, [value]);
  return (
    <svg className="qr" viewBox={`0 0 ${size} ${size}`} shapeRendering="crispEdges" role="img" aria-label="Código QR para conectar la tablet">
      <path d={path} fill="#000" />
    </svg>
  );
}
