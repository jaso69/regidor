import { useEffect, useState } from "react";
import { tr } from "../idioma.js";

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
        <h1>{tr("Conectar esta tablet", "Connect this tablet")}</h1>
        <p><strong>1.</strong>{tr(" Instala la aplicación, si no la tiene ya.", " Install the app, if it is not there already.")}</p>
        <a className="big" href={APK} download>{tr("Instalar la aplicación", "Install the app")}</a>
        <p><strong>2.</strong>{tr(" Vuelve aquí y ábrela.", " Come back here and open it.")}</p>
        <a className="big primary" href={link}>{tr("Abrir en la aplicación", "Open in the app")}</a>
        <button className="link" onClick={onBrowser}>{tr("Usarlo en el navegador, sin instalar nada", "Use it in the browser, without installing anything")}</button>
      </div>
    </div>
  );
}
