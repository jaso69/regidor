import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ApiError } from "../api/client.js";
import { auth, system } from "../api/editor.js";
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
          {info.data.integrated && (
            <div className="card">
              <h3>Copia de seguridad</h3>
              <p className="muted small">Guarda o recupera los equipos de la sala y el catálogo. Los mandos no van en ella.</p>
              <Link className="button" to="/editor/ajustes/copia">Copia de los equipos</Link>
            </div>
          )}
        </>
      )}
      <details>
        <summary className="muted">Avanzado</summary>
        <p className="muted small">
          Un mando puede manejar equipos de otras salas si cada una tiene su servidor jaso-rc. Con una sola sala no hace falta
          tocar nada aquí.
        </p>
        <p><Link to="/editor/ajustes/servidores">Servidores de control</Link></p>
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
