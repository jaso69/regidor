import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ApiError } from "../api/client.js";
import { auth, layouts, panels, servers } from "../api/editor.js";
import type { Diagnostics } from "../api/types.js";
import { deviceTitle, generateLayout, type RoomDevice } from "./generate.js";
import { useRoomDevices } from "./room.js";
import { forgetDraft } from "./LayoutEditor.js";
import { ConnectTablet, type Pairing } from "./ConnectTablet.js";
import type { PanelView } from "../api/types.js";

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

const deviceKey = (d: RoomDevice) => `${d.serverId} ${d.device.id}`;

export function LayoutsPage() {
  const queryClient = useQueryClient();
  const list = useQuery({ queryKey: ["layouts"], queryFn: layouts.list });
  const room = useRoomDevices();
  const [name, setName] = useState("");
  // Los que se quitan, y no los que se ponen: por defecto van todos, también los nuevos.
  const [excluded, setExcluded] = useState<ReadonlySet<string>>(new Set());
  const [error, setError] = useState<string | null>(null);
  const navigate = useNavigate();
  const devices = room.data?.devices ?? [];
  const [removing, setRemoving] = useState<string | null>(null);
  const act = async (fn: () => Promise<unknown>, failed: string) => {
    setError(null);
    try {
      await fn();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : failed);
    }
    void queryClient.invalidateQueries({ queryKey: ["layouts"] });
  };

  return (
    <section className="page">
      <h2>Mandos</h2>
      <p className="muted small">Lo que se verá en las tablets: botones, niveles y estados de los equipos de la sala. Si das de alta un equipo o una opción, ábrelo con «Editar» y añádelo.</p>
      {error && <p className="error">{error}</p>}
      {list.data?.map((layout) => (
        <article key={layout.id} className="row">
          <strong>{layout.name}</strong>
          <span className="spacer" />
          {removing === layout.id ? (
            <>
              <span className="warning small">¿Borrar este mando?</span>
              <button
                className="danger"
                onClick={() =>
                  void act(async () => {
                    setRemoving(null);
                    await layouts.remove(layout.id);
                    forgetDraft(layout.id);
                  }, "No se pudo borrar.")
                }
              >
                Sí, borrar
              </button>
              <button onClick={() => setRemoving(null)}>No</button>
            </>
          ) : (
            <>
              <Link className="button primary" to={`/editor/mandos/${layout.id}`}>Editar</Link>
              <button
                onClick={() =>
                  void act(async () => {
                    const { layout: original } = await layouts.get(layout.id);
                    await layouts.create({ ...original, name: `${layout.name} (copia)` });
                  }, "No se pudo duplicar.")
                }
              >
                Duplicar
              </button>
              <button onClick={() => setRemoving(layout.id)}>Borrar</button>
            </>
          )}
        </article>
      ))}

      <form
        className="card"
        onSubmit={async (e) => {
          e.preventDefault();
          setError(null);
          try {
            const created = await layouts.create(generateLayout(name.trim(), devices.filter((d) => !excluded.has(deviceKey(d)))));
            navigate(`/editor/mandos/${created.id}`);
          } catch (err) {
            setError(err instanceof ApiError ? err.message : "No se pudo crear el mando.");
          }
        }}
      >
        <h3>Crear un mando</h3>
        <input placeholder="Nombre del mando (p. ej. Aula 3)" value={name} onChange={(e) => setName(e.target.value)} />
        {room.isLoading && <p className="muted small">Buscando los equipos…</p>}
        {(room.data?.failed || room.error) && <p className="warning small">El control de los equipos no responde: el mando puede salir sin algunos.</p>}
        {devices.length > 0 && (
          <fieldset className="checks">
            <legend className="muted small">Sale ya hecho, con los botones de estos equipos. Después se cambia lo que haga falta.</legend>
            {devices.map((d) => {
              const key = deviceKey(d);
              return (
                <label key={key}>
                  <input
                    type="checkbox"
                    checked={!excluded.has(key)}
                    onChange={(e) => {
                      const next = new Set(excluded);
                      if (e.target.checked) next.delete(key);
                      else next.add(key);
                      setExcluded(next);
                    }}
                  />
                  {deviceTitle(d.device.id)}
                </label>
              );
            })}
          </fieldset>
        )}
        {room.data && !room.data.failed && devices.length === 0 && (
          <p className="muted small">
            Todavía no hay equipos. Si los <Link to="/editor/equipos">añades antes</Link>, el mando sale ya hecho con sus botones.
          </p>
        )}
        <button type="submit" disabled={name.trim() === "" || room.isLoading}>Crear mando</button>
      </form>
    </section>
  );
}

export function PanelsPage() {
  const queryClient = useQueryClient();
  // La tablet que se está conectando. `pairedAt` es el de antes: cuando cambie, es que ya ha entrado.
  const [pairing, setPairing] = useState<Pairing | null>(null);
  const list = useQuery({
    queryKey: ["panels"],
    queryFn: panels.list,
    refetchInterval: pairing ? 1_500 : 15_000,
  });
  const layoutList = useQuery({ queryKey: ["layouts"], queryFn: layouts.list });
  const [form, setForm] = useState({ name: "", layoutId: "" });
  const [error, setError] = useState<string | null>(null);

  const refresh = () => void queryClient.invalidateQueries({ queryKey: ["panels"] });
  const act = async (fn: () => Promise<unknown>) => {
    setError(null);
    try {
      await fn();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "El equipo no responde.");
    }
    refresh();
  };
  const connect = async (panel: PanelView) => {
    const created = await panels.pairingCode(panel.id);
    setPairing({ panelId: panel.id, pairedAt: panel.pairedAt, ...created });
  };

  const available = layoutList.data ?? [];
  // Con un solo mando no hay nada que elegir.
  const layoutId = form.layoutId || (available.length === 1 ? available[0]!.id : "");

  return (
    <section className="page">
      <h2>Tablets</h2>
      <p className="muted small">
        Cada tablet se conecta una sola vez, apuntando con su cámara a un código. Después entra sola, también tras un corte de luz.
      </p>
      {error && <p className="error">{error}</p>}

      {list.data?.map((panel) => {
        const layoutName = available.find((l) => l.id === panel.layoutId)?.name;
        const current = pairing?.panelId === panel.id ? pairing : null;
        return (
          <article key={panel.id} className="row">
            <div>
              <strong>{panel.name}</strong>
              <div className="muted small">
                {layoutName && `Mando «${layoutName}» · `}
                {panel.paired ? "conectada" : "sin conectar"}
                {panel.lastSeenAt && ` · vista ${new Date(panel.lastSeenAt).toLocaleString()}`}
              </div>
            </div>
            <span className="spacer" />
            {!current && (
              <button onClick={() => void act(() => connect(panel))}>{panel.paired ? "Conectar otra vez" : "Conectar"}</button>
            )}
            {panel.paired && !current && <button onClick={() => void act(() => panels.revoke(panel.id))}>Desconectar</button>}
            <button
              onClick={() => {
                if (current) setPairing(null);
                void act(() => panels.remove(panel.id));
              }}
            >
              Borrar
            </button>
            {current && (
              <ConnectTablet
                key={current.code}
                pairing={current}
                connected={panel.paired && panel.pairedAt !== current.pairedAt}
                onRenew={() => void act(() => connect(panel))}
                onClose={() => setPairing(null)}
              />
            )}
          </article>
        );
      })}

      {layoutList.data && available.length === 0 ? (
        <p>
          Primero hace falta un mando. <Link to="/editor/mandos">Crear un mando</Link>
        </p>
      ) : (
        <form
          className="card"
          onSubmit={(e) => {
            e.preventDefault();
            void act(async () => {
              const created = await panels.create(form.name, layoutId);
              setForm({ name: "", layoutId: "" });
              await connect(created);
            });
          }}
        >
          <h3>Añadir una tablet</h3>
          <input placeholder="Nombre de la tablet (p. ej. Aula 3)" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
          <select aria-label="Mando" value={layoutId} onChange={(e) => setForm({ ...form, layoutId: e.target.value })}>
            <option value="">Elige un mando…</option>
            {available.map((l) => (
              <option key={l.id} value={l.id}>{l.name}</option>
            ))}
          </select>
          <button type="submit" disabled={!form.name.trim() || !layoutId}>Añadir y conectar</button>
        </form>
      )}
    </section>
  );
}
