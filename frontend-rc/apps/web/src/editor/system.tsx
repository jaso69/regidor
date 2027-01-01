import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ApiError } from "../api/client.js";
import { auth, backup, system, type BackupSummary } from "../api/editor.js";
import { ServersPage } from "./pages.js";
import { tr } from "../idioma.js";

/**
 * Lo que se sabe del equipo donde corre el servidor. El servidor de referencia en TypeScript no
 * tiene esta ruta: ahí no hay un jaso-rc al lado, y los servidores se dan de alta a mano.
 */
export function useSystem() {
  return useQuery({ queryKey: ["system"], queryFn: system.get, retry: false });
}

/** La interfaz de jaso-rc, servida por este mismo origen y con esta misma sesión. */
export function ControlFrame({ src, title }: { src: string; title: string }) {
  return <iframe className="control-frame" src={src} title={title} />;
}

export function DevicesPage() {
  const info = useSystem();
  if (info.isLoading) return <p className="muted">{tr("Cargando…", "Loading…")}</p>;
  return info.data?.integrated ? <ControlFrame src="/ui/devices" title={tr("Equipos", "Devices")} /> : <ServersPage />;
}

/** `http://192.168.1.20`, con el puerto solo si no es el de siempre. */
export function baseUrlOf(address: string, port: number): string {
  return `http://${address}${port === 80 ? "" : `:${port}`}`;
}

export function SettingsPage() {
  const info = useSystem();
  const queryClient = useQueryClient();
  const navigate = useNavigate();

  return (
    <section className="page">
      <h2>{tr("Ajustes", "Settings")}</h2>
      {info.data && (
        <>
          <RemoteAccess
            hasPassword={info.data.hasPassword}
            urls={info.data.addresses.map((a) => `${baseUrlOf(a, info.data.port)}/editor`)}
            onChange={() => void queryClient.invalidateQueries({ queryKey: ["system"] })}
          />
          {info.data.integrated && <Backup />}
        </>
      )}
      <details>
        <summary className="muted">{tr("Avanzado", "Advanced")}</summary>
        <p className="muted small">{tr("Un mando puede manejar equipos de otras salas si cada una tiene su servidor jaso-rc. Con una sola sala no hace falta tocar nada aquí.", "A panel can control devices in other rooms if each one has its own jaso-rc server. With a single room there is nothing to change here.")}</p>
        <p><Link to="/editor/ajustes/servidores">{tr("Servidores de control", "Control servers")}</Link></p>
        {info.data?.integrated && <p><Link to="/editor/ajustes/borrar">{tr("Borrar todos los equipos", "Delete all the devices")}</Link></p>}
        <button
          onClick={async () => {
            await auth.logout();
            queryClient.clear();
            navigate("/login");
          }}
        >{tr("Cerrar sesión", "Log out")}</button>
        {info.data?.integrated && (
          <p className="muted small">{tr("Para apagar Regidor: botón derecho en su icono, «Apagar Regidor». Las tablets dejarán de manejar la sala.", "To turn Regidor off: right-click its icon, “Turn Regidor off”. The tablets will stop controlling the room.")}</p>
        )}
        {info.data && <p className="muted small">{tr("Versión ", "Version ")}{info.data.version}</p>}
      </details>
    </section>
  );
}

function RemoteAccess({ hasPassword, urls, onChange }: { hasPassword: boolean; urls: string[]; onChange: () => void }) {
  const [password, setPassword] = useState("");
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);

  const apply = async (value: string, done: string) => {
    try {
      await auth.setPassword(value);
      setPassword("");
      setMessage({ ok: true, text: done });
      onChange();
    } catch (err) {
      setMessage({ ok: false, text: err instanceof ApiError ? err.message : tr("No se pudo guardar.", "Could not save.") });
    }
  };

  return (
    <form
      className="card"
      onSubmit={(e) => {
        e.preventDefault();
        void apply(password, tr("Contraseña guardada.", "Password saved."));
      }}
    >
      <h3>{tr("Configurar desde otro ordenador", "Set up from another computer")}</h3>
      {hasPassword ? (
        <p className="muted small">{tr("Abre ", "Open ")}{urls.length > 0 ? urls.map((u, i) => <span key={u}>{i > 0 && tr(" o ", " or ")}<strong>{u}</strong></span>) : tr("la dirección de este equipo", "this computer's address")}{tr(" y escribe la contraseña.", " and enter the password.")}</p>
      ) : (
        <p className="muted small">{tr("Ahora solo se puede desde este equipo. Pon una contraseña para entrar también desde otros.", "Right now it is only possible from this computer. Set a password to log in from others too.")}</p>
      )}
      <input
        type="password"
        autoComplete="new-password"
        aria-label={tr("Contraseña nueva", "New password")}
        placeholder={hasPassword ? tr("Contraseña nueva", "New password") : tr("Contraseña (8 caracteres o más)", "Password (8 characters or more)")}
        value={password}
        onChange={(e) => setPassword(e.target.value)}
      />
      <div className="buttons">
        <button type="submit" disabled={password.length < 8}>{hasPassword ? tr("Cambiar", "Change") : tr("Poner contraseña", "Set password")}</button>
        {hasPassword && (
          <button type="button" onClick={() => void apply("", tr("Contraseña quitada: solo se puede entrar desde este equipo.", "Password removed: you can only log in from this computer."))}>{tr("Quitar", "Remove")}</button>
        )}
      </div>
      {message && <p className={message.ok ? "small" : "error small"} role="status">{message.text}</p>}
    </form>
  );
}

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
const named = (list: string[], one: string, many: string) => count(list.length, one, many) + (list.length > 0 ? ` (${list.join(", ")})` : "");

/** Todo lo de la sala en un fichero: para volver atrás, o para pasarlo a otro ordenador. */
export function Backup() {
  const queryClient = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const [found, setFound] = useState<{ file: File; summary: BackupSummary } | null>(null);
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);

  const run = async (what: () => Promise<void>) => {
    setBusy(true);
    setMessage(null);
    try {
      await what();
    } catch (err) {
      setFound(null);
      setMessage({ ok: false, text: err instanceof ApiError ? err.message : tr("Regidor no contesta. Prueba otra vez.", "Regidor is not responding. Try again.") });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card">
      <h3>{tr("Copia de seguridad", "Backup")}</h3>
      <p className="muted small">{tr("Un fichero con todo lo de la sala: equipos, macros, mandos, imágenes y tablets. Sirve para volver atrás o para pasarla a otro ordenador. Lleva las contraseñas de los equipos: guárdalo en un sitio seguro.", "A file with everything in the room: devices, macros, panels, images and tablets. Use it to go back or to move the room to another computer. It contains the devices' passwords: keep it somewhere safe.")}</p>
      <input
        ref={input}
        type="file"
        hidden
        aria-label={tr("Fichero de la copia", "Backup file")}
        onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = "";
          if (file) void run(async () => setFound({ file, summary: await backup.check(file) }));
        }}
      />
      {found ? (
        <div role="alertdialog" className="found" aria-label={tr("Recuperar la copia", "Restore the backup")}>
          <p>
            <strong>
              {found.summary.soloEquipos ? tr("Copia antigua, solo con los equipos", "Old backup, with the devices only") : tr(`Copia del ${new Date(found.summary.creada).toLocaleString("es", { dateStyle: "long", timeStyle: "short" })}`, `Backup from ${new Date(found.summary.creada).toLocaleString("en", { dateStyle: "long", timeStyle: "short" })}`)}
            </strong>
          </p>
          <p>
            {count(found.summary.equipos, tr("equipo", "device"), tr("equipos", "devices"))}
            {!found.summary.soloEquipos && `, ${named(found.summary.mandos, tr("mando", "panel"), tr("mandos", "panels"))} ${tr("y", "and")} ${named(found.summary.tablets, tr("tablet", "tablet"), tr("tablets", "tablets"))}`}.
          </p>
          <p className="muted small">
            {found.summary.soloEquipos
              ? tr("Sustituye los equipos y las macros que hay ahora. Los mandos y las tablets no se tocan.", "Replaces the current devices and macros. Panels and tablets are not touched.")
              : tr("Sustituye todo lo que hay ahora. Las tablets conectadas después de hacer la copia habrá que conectarlas otra vez.", "Replaces everything there is now. Tablets connected after the backup was made will have to be connected again.")}{" "}{tr("Si no lo tienes guardado, ", "If you have not saved it, ")}<a href={backup.url}>{tr("guarda antes una copia de lo de ahora", "save a backup of the current room first")}</a>.
          </p>
          <div className="buttons">
            <button
              disabled={busy}
              onClick={() =>
                void run(async () => {
                  await backup.restore(found.file);
                  setFound(null);
                  setMessage({ ok: true, text: tr("Copia recuperada.", "Backup restored.") });
                  await queryClient.invalidateQueries();
                })
              }
            >
              {busy ? tr("Recuperando…", "Restoring…") : tr("Sustituir y recuperar", "Replace and restore")}
            </button>
            <button disabled={busy} onClick={() => setFound(null)}>{tr("Cancelar", "Cancel")}</button>
          </div>
        </div>
      ) : (
        <div className="buttons">
          <a className="button" href={backup.url}>{tr("Guardar una copia", "Save a backup")}</a>
          <button disabled={busy} onClick={() => input.current?.click()}>{busy ? tr("Leyendo…", "Reading…") : tr("Recuperar una copia", "Restore a backup")}</button>
        </div>
      )}
      {message && <p className={message.ok ? "small" : "error small"} role="status">{message.text}</p>}
    </div>
  );
}
