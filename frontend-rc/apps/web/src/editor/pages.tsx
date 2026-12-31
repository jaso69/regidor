import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ApiError } from "../api/client.js";
import { auth, layouts, panels, servers } from "../api/editor.js";
import type { Diagnostics } from "../api/types.js";
import { emptyLayout } from "./LayoutEditor.js";
import { baseUrlOf, useSystem } from "./system.js";

export function Login() {
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const navigate = useNavigate();

  return (
    <form
      className="centered card"
      onSubmit={async (e) => {
        e.preventDefault();
        setError(null);
        try {
          await auth.login(password);
          navigate("/editor");
        } catch (err) {
          setError(
            err instanceof ApiError
              ? err.status === 409
                ? "Todavía no hay contraseña. Se pone en el equipo de la sala, en Ajustes."
                : err.message
              : "No se pudo entrar.",
          );
        }
      }}
    >
      <h1>Regidor</h1>
      <p className="muted small">Si estás en el equipo de la sala, abre Regidor desde su icono: no pide contraseña.</p>
      <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="Contraseña" autoFocus />
      <button type="submit">Entrar</button>
      {error && <p className="error">{error}</p>}
    </form>
  );
}

export function ServersPage() {
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey: ["servers"], queryFn: servers.list });
  const [form, setForm] = useState({ name: "", baseUrl: "", token: "", insecure: false });

  const create = useMutation({
    mutationFn: () => servers.create(form),
    onSuccess: () => {
      setForm({ name: "", baseUrl: "", token: "", insecure: false });
      void queryClient.invalidateQueries({ queryKey: ["servers"] });
    },
  });

  return (
    <section className="page">
      <h2>Servidores jaso-rc</h2>

      {list.data?.map((server) => (
        <article key={server.id} className="row">
          <div>
            <strong>{server.name}</strong>
            <div className="muted small">{server.baseUrl}</div>
          </div>
          <CapabilityBadge capability={server.capability} />
          {server.insecure && <span className="badge warning">certificado no verificado</span>}
          <DiagnosticsButton id={server.id} />
          <button
            onClick={async () => {
              await servers.remove(server.id);
              void queryClient.invalidateQueries({ queryKey: ["servers"] });
            }}
          >
            Borrar
          </button>
        </article>
      ))}

      <h3>Añadir</h3>
      <form
        className="card"
        onSubmit={(e) => {
          e.preventDefault();
          create.mutate();
        }}
      >
        <input placeholder="Nombre" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        <input placeholder="https://192.168.1.10:8080" value={form.baseUrl} onChange={(e) => setForm({ ...form, baseUrl: e.target.value })} />
        <input placeholder="Token (jaso-rc -gen-token)" value={form.token} onChange={(e) => setForm({ ...form, token: e.target.value })} />
        <label className="checkbox">
          <input type="checkbox" checked={form.insecure} onChange={(e) => setForm({ ...form, insecure: e.target.checked })} />
          Aceptar certificado autofirmado sin verificar
        </label>
        <button type="submit" disabled={create.isPending}>Añadir</button>
        {create.error && <p className="error">{String(create.error)}</p>}
      </form>
    </section>
  );
}

function CapabilityBadge({ capability }: { capability: string }) {
  if (capability === "readonly") return <span className="badge">solo lectura</span>;
  if (capability === "full") return <span className="badge ok">control</span>;
  return <span className="badge muted">sin comprobar</span>;
}

function DiagnosticsButton({ id }: { id: string }) {
  const [result, setResult] = useState<Diagnostics | null>(null);

  return (
    <>
      <button onClick={async () => setResult(await servers.diagnostics(id))}>Diagnóstico</button>
      {result && (
        <div className="diagnostics">
          <p>
            <Dot ok={result.health.ok} /> Servidor: {result.health.ok ? "accesible" : result.health.message}
          </p>
          <p>
            <Dot ok={result.devices.ok} />{" "}
            {result.devices.ok ? `${result.devices.count} equipo(s)` : result.devices.message}
          </p>
          <p className="muted small">
            {result.tls.https ? (result.tls.certificateVerified ? "HTTPS verificado" : "HTTPS sin verificar") : "sin TLS"}
          </p>
        </div>
      )}
    </>
  );
}

const Dot = ({ ok }: { ok: boolean }) => <span className={ok ? "dot ok" : "dot bad"} />;

export function LayoutsPage() {
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey: ["layouts"], queryFn: layouts.list });
  const [name, setName] = useState("");
  const navigate = useNavigate();

  return (
    <section className="page">
      <h2>Mandos</h2>
      <p className="muted small">Lo que se verá en las tablets: botones, niveles y estados de los equipos de la sala.</p>
      {list.data?.map((layout) => (
        <article key={layout.id} className="row">
          <Link to={`/editor/mandos/${layout.id}`}>{layout.name}</Link>
          <button
            onClick={async () => {
              try {
                await layouts.remove(layout.id);
                void queryClient.invalidateQueries({ queryKey: ["layouts"] });
              } catch (err) {
                alert(err instanceof ApiError ? err.message : "No se pudo borrar.");
              }
            }}
          >
            Borrar
          </button>
        </article>
      ))}

      <form
        className="card"
        onSubmit={async (e) => {
          e.preventDefault();
          // Sin este try/catch, un fallo al crear (un 400 del servidor, o una excepción
          // de la propia página) dejaba el botón «sin hacer nada»: ni mensaje ni pista.
          try {
            const created = await layouts.create(emptyLayout(name));
            navigate(`/editor/mandos/${created.id}`);
          } catch (err) {
            alert(err instanceof ApiError ? err.message : "No se pudo crear el mando.");
          }
        }}
      >
        <input placeholder="Nombre del mando (p. ej. Aula 3)" value={name} onChange={(e) => setName(e.target.value)} />
        <button type="submit" disabled={name.trim() === ""}>Crear mando</button>
      </form>
    </section>
  );
}

export function PanelsPage() {
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey: ["panels"], queryFn: panels.list });
  const layoutList = useQuery({ queryKey: ["layouts"], queryFn: layouts.list });
  const info = useSystem();
  const [form, setForm] = useState({ name: "", layoutId: "" });
  const [code, setCode] = useState<{ panelId: string; code: string } | null>(null);

  const refresh = () => void queryClient.invalidateQueries({ queryKey: ["panels"] });

  return (
    <section className="page">
      <h2>Tablets</h2>
      <p className="muted small">
        Cada tablet se conecta una vez con un código. Después arranca sola, también tras un corte de luz.
      </p>

      {list.data?.map((panel) => (
        <article key={panel.id} className="row">
          <div>
            <strong>{panel.name}</strong>
            <div className="muted small">
              {panel.paired ? "conectada" : "sin conectar"}
              {panel.lastSeenAt && ` · vista ${new Date(panel.lastSeenAt).toLocaleString()}`}
            </div>
          </div>
          <button
            onClick={async () => {
              const created = await panels.pairingCode(panel.id);
              setCode({ panelId: panel.id, code: created.code });
              refresh();
            }}
          >
            Generar código
          </button>
          {panel.paired && (
            <button
              onClick={async () => {
                await panels.revoke(panel.id);
                refresh();
              }}
            >
              Desconectar
            </button>
          )}
          <button
            onClick={async () => {
              await panels.remove(panel.id);
              refresh();
            }}
          >
            Borrar
          </button>
          {code?.panelId === panel.id && (
            <div className="code-callout">
              {/* Se muestra una sola vez, como el token de `jaso-rc -gen-token`. */}
              <span className="code">{code.code}</span>
              <span className="muted small">Válido 10 minutos, un solo uso.
                {info.data?.addresses[0] && <> Escríbelo en la tablet, en <strong>{baseUrlOf(info.data.addresses[0], info.data.port)}/p</strong></>}
              </span>
            </div>
          )}
        </article>
      ))}

      <form
        className="card"
        onSubmit={async (e) => {
          e.preventDefault();
          await panels.create(form.name, form.layoutId);
          setForm({ name: "", layoutId: "" });
          refresh();
        }}
      >
        <input placeholder="Nombre de la tablet (p. ej. Aula 3)" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        <select value={form.layoutId} onChange={(e) => setForm({ ...form, layoutId: e.target.value })}>
          <option value="">Elige un mando…</option>
          {layoutList.data?.map((l) => (
            <option key={l.id} value={l.id}>{l.name}</option>
          ))}
        </select>
        <button type="submit" disabled={!form.name || !form.layoutId}>Añadir tablet</button>
      </form>
    </section>
  );
}
