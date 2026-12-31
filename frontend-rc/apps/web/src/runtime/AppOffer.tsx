import { useEffect, useState } from "react";

const APK = "/regidor.apk";

/** ¿Es una tablet Android en un navegador, y este equipo tiene la aplicación para darle? */
export function useAppOffer(code: string | null): "checking" | "yes" | "no" {
  const possible = code !== null && /Android/.test(navigator.userAgent) && !/RegidorApp\//.test(navigator.userAgent);
  const [state, setState] = useState<"checking" | "yes" | "no">(possible ? "checking" : "no");
  useEffect(() => {
    if (!possible) return;
    let alive = true;
    fetch(APK, { method: "HEAD" })
      .then((r) => r.ok, () => false)
      .then((ok) => alive && setState(ok ? "yes" : "no"));
    return () => { alive = false; };
  }, [possible]);
  return possible ? state : "no";
}

/** Tras el QR, antes de gastar el código: vale una vez, y lo tiene que gastar quien se vaya a usar. */
export function AppOffer({ code, onBrowser }: { code: string; onBrowser: () => void }) {
  // Al volver de instalarla, el navegador puede recargar la página: que el código siga ahí.
  useEffect(() => {
    window.history.replaceState(null, "", `${window.location.pathname}#${code}`);
    return () => window.history.replaceState(null, "", window.location.pathname);
  }, [code]);
  const link = `regidor://conectar?dir=${encodeURIComponent(window.location.host)}&codigo=${code}`;
  return (
    <div className="centered">
      <div className="card offer">
        <h1>Conectar esta tablet</h1>
        <p><strong>1.</strong> Instala la aplicación, si no la tiene ya.</p>
        <a className="big" href={APK} download>Instalar la aplicación</a>
        <p><strong>2.</strong> Vuelve aquí y ábrela.</p>
        <a className="big primary" href={link}>Abrir en la aplicación</a>
        <button className="link" onClick={onBrowser}>Usarlo en el navegador, sin instalar nada</button>
      </div>
    </div>
  );
}
