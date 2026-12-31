import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ApiError } from "../api/client.js";
import { auth, backup, system, type BackupSummary } from "../api/editor.js";
import { ServersPage } from "./pages.js";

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
  if (info.isLoading) return <p className="muted">Cargando…</p>;
  return info.data?.integrated ? <ControlFrame src="/ui/devices" title="Equipos" /> : <ServersPage />;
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
      <h2>Ajustes</h2>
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
        <summary className="muted">Avanzado</summary>
        <p className="muted small">
          Un mando puede manejar equipos de otras salas si cada una tiene su servidor jaso-rc. Con una sola sala no hace falta
          tocar nada aquí.
        </p>
        <p><Link to="/editor/ajustes/servidores">Servidores de control</Link></p>
        {info.data?.integrated && <p><Link to="/editor/ajustes/borrar">Borrar todos los equipos</Link></p>}
        <button
          onClick={async () => {
            await auth.logout();
            queryClient.clear();
            navigate("/login");
          }}
        >
          Cerrar sesión
        </button>
        {info.data?.integrated && (
          <p className="muted small">Para apagar Regidor: botón derecho en su icono, «Apagar Regidor». Las tablets dejarán de manejar la sala.</p>
        )}
        {info.data && <p className="muted small">Versión {info.data.version}</p>}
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
      setMessage({ ok: false, text: err instanceof ApiError ? err.message : "No se pudo guardar." });
    }
  };

  return (
    <form
      className="card"
      onSubmit={(e) => {
        e.preventDefault();
        void apply(password, "Contraseña guardada.");
      }}
    >
      <h3>Configurar desde otro ordenador</h3>
      {hasPassword ? (
        <p className="muted small">
          Abre {urls.length > 0 ? urls.map((u, i) => <span key={u}>{i > 0 && " o "}<strong>{u}</strong></span>) : "la dirección de este equipo"} y
          escribe la contraseña.
        </p>
      ) : (
        <p className="muted small">Ahora solo se puede desde este equipo. Pon una contraseña para entrar también desde otros.</p>
      )}
      <input
        type="password"
        autoComplete="new-password"
        aria-label="Contraseña nueva"
        placeholder={hasPassword ? "Contraseña nueva" : "Contraseña (8 caracteres o más)"}
        value={password}
        onChange={(e) => setPassword(e.target.value)}
      />
      <div className="buttons">
        <button type="submit" disabled={password.length < 8}>{hasPassword ? "Cambiar" : "Poner contraseña"}</button>
        {hasPassword && (
          <button type="button" onClick={() => void apply("", "Contraseña quitada: solo se puede entrar desde este equipo.")}>
            Quitar
          </button>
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
      setMessage({ ok: false, text: err instanceof ApiError ? err.message : "Regidor no contesta. Prueba otra vez." });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card">
      <h3>Copia de seguridad</h3>
      <p className="muted small">
        Un fichero con todo lo de la sala: equipos, macros, mandos, imágenes y tablets. Sirve para volver atrás o para pasarla a otro ordenador.
        Lleva las contraseñas de los equipos: guárdalo en un sitio seguro.
      </p>
      <input
        ref={input}
        type="file"
        hidden
        aria-label="Fichero de la copia"
        onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = "";
          if (file) void run(async () => setFound({ file, summary: await backup.check(file) }));
        }}
      />
      {found ? (
        <div role="alertdialog" className="found" aria-label="Recuperar la copia">
          <p>
            <strong>
              {found.summary.soloEquipos ? "Copia antigua, solo con los equipos" : `Copia del ${new Date(found.summary.creada).toLocaleString("es", { dateStyle: "long", timeStyle: "short" })}`}
            </strong>
          </p>
          <p>
            {count(found.summary.equipos, "equipo", "equipos")}
            {!found.summary.soloEquipos && `, ${named(found.summary.mandos, "mando", "mandos")} y ${named(found.summary.tablets, "tablet", "tablets")}`}.
          </p>
          <p className="muted small">
            {found.summary.soloEquipos
              ? "Sustituye los equipos y las macros que hay ahora. Los mandos y las tablets no se tocan."
              : "Sustituye todo lo que hay ahora. Las tablets conectadas después de hacer la copia habrá que conectarlas otra vez."}{" "}
            Si no lo tienes guardado, <a href={backup.url}>guarda antes una copia de lo de ahora</a>.
          </p>
          <div className="buttons">
            <button
              disabled={busy}
              onClick={() =>
                void run(async () => {
                  await backup.restore(found.file);
                  setFound(null);
                  setMessage({ ok: true, text: "Copia recuperada." });
                  await queryClient.invalidateQueries();
                })
              }
            >
              {busy ? "Recuperando…" : "Sustituir y recuperar"}
            </button>
            <button disabled={busy} onClick={() => setFound(null)}>Cancelar</button>
          </div>
        </div>
      ) : (
        <div className="buttons">
          <a className="button" href={backup.url}>Guardar una copia</a>
          <button disabled={busy} onClick={() => input.current?.click()}>{busy ? "Leyendo…" : "Recuperar una copia"}</button>
        </div>
      )}
      {message && <p className={message.ok ? "small" : "error small"} role="status">{message.text}</p>}
    </div>
  );
}
