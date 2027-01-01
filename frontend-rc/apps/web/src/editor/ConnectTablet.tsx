import { useEffect, useMemo, useState } from "react";
import { encode } from "uqr";
import { baseUrlOf, useSystem } from "./system.js";
import { tr } from "../idioma.js";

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
        <p className="done">{tr("✓ Tablet conectada", "✓ Tablet connected")}</p>
        <button onClick={onClose}>{tr("Hecho", "Done")}</button>
      </div>
    );
  }
  if (expired) {
    return (
      <div className="connect" role="status">
        <p>{tr("El código ha caducado.", "The code has expired.")}</p>
        <button onClick={onRenew}>{tr("Sacar otro", "Get another")}</button>
        <button onClick={onClose}>{tr("Cancelar", "Cancel")}</button>
      </div>
    );
  }
  if (info.isLoading) return <p className="muted">{tr("Cargando…", "Loading…")}</p>;

  const urls = tabletBaseUrls(window.location, info.data);
  const base = urls[chosen] ?? urls[0];
  if (!base) {
    return (
      <div className="connect" role="status">
        <p>{tr("Este equipo no está conectado a la red. Conéctalo a la misma red que la tablet y vuelve a probar.", "This computer is not connected to the network. Connect it to the same network as the tablet and try again.")}</p>
        <button onClick={() => void info.refetch()}>{tr("Volver a probar", "Try again")}</button>
        <button onClick={onClose}>{tr("Cancelar", "Cancel")}</button>
      </div>
    );
  }

  return (
    <div className="connect">
      <Qr value={`${base}/p#${pairing.code}`} />
      <div className="steps">
        <p>{tr("Con la tablet en la misma red que este equipo, abre su cámara, apunta al código y toca el enlace que salga.", "With the tablet on the same network as this computer, open its camera, point it at the code and tap the link that appears.")}</p>
        <p>{tr("Si es Android, ahí mismo se instala la aplicación, para verlo a pantalla completa.", "If it is Android, the app is installed right there, to see it full screen.")}</p>
        <p className="muted small">{tr("¿No tiene cámara? Escribe ", "No camera? Type ")}<strong>{base}/p</strong>{tr(" en su navegador, o en la aplicación, y después este código:", " in its browser, or in the app, and then this code:")}</p>
        <span className="code">{pairing.code}</span>
        {urls.length > 1 && (
          <label className="small muted">{tr("Este equipo está en varias redes. La de la tablet:", "This computer is on several networks. The tablet's:")}{" "}
            <select value={chosen} onChange={(e) => setChosen(Number(e.target.value))}>
              {urls.map((u, i) => (
                <option key={u} value={i}>{u.replace("http://", "")}</option>
              ))}
            </select>
          </label>
        )}
        <p className="muted small">{tr("Vale 10 minutos y para una sola tablet.", "Valid for 10 minutes and for one tablet only.")}</p>
        <button onClick={onClose}>{tr("Cancelar", "Cancel")}</button>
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
    <svg className="qr" viewBox={`0 0 ${size} ${size}`} shapeRendering="crispEdges" role="img" aria-label={tr("Código QR para conectar la tablet", "QR code to connect the tablet")}>
      <path d={path} fill="#000" />
    </svg>
  );
}
