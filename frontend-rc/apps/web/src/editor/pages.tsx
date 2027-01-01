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
import { toggleLanguage, tr } from "../idioma.js";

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
                ? tr("Todavía no hay contraseña. Se pone en el equipo de la sala, en Ajustes.", "There is no password yet. It is set on the room computer, in Settings.")
                : err.message
              : tr("No se pudo entrar.", "Could not log in."),
          );
        }
      }}
    >
      <h1>Regidor</h1>
      <p className="muted small">{tr("Si estás en el equipo de la sala, abre Regidor desde su icono: no pide contraseña.", "If you are at the room computer, open Regidor from its icon: it does not ask for a password.")}</p>
      <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder={tr("Contraseña", "Password")} autoFocus />
      <button type="submit">{tr("Entrar", "Log in")}</button>
      {error && <p className="error">{error}</p>}
      <button type="button" className="link" onClick={toggleLanguage}>{tr("English", "Español")}</button>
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
      <h2>{tr("Servidores jaso-rc", "jaso-rc servers")}</h2>

      {list.data?.map((server) => (
        <article key={server.id} className="row">
          <div>
            <strong>{server.name === "Este equipo" ? tr("Este equipo", "This computer") : server.name}</strong>
            <div className="muted small">{server.baseUrl}</div>
          </div>
          <CapabilityBadge capability={server.capability} />
          {server.insecure && <span className="badge warning">{tr("certificado no verificado", "certificate not verified")}</span>}
          <DiagnosticsButton id={server.id} />
          <button
            onClick={async () => {
              await servers.remove(server.id);
              void queryClient.invalidateQueries({ queryKey: ["servers"] });
            }}
          >{tr("Borrar", "Delete")}</button>
        </article>
      ))}

      <h3>{tr("Añadir", "Add")}</h3>
      <form
        className="card"
        onSubmit={(e) => {
          e.preventDefault();
          create.mutate();
        }}
      >
        <input placeholder={tr("Nombre", "Name")} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        <input placeholder="https://192.168.1.10:8080" value={form.baseUrl} onChange={(e) => setForm({ ...form, baseUrl: e.target.value })} />
        <input placeholder="Token (jaso-rc -gen-token)" value={form.token} onChange={(e) => setForm({ ...form, token: e.target.value })} />
        <label className="checkbox">
          <input type="checkbox" checked={form.insecure} onChange={(e) => setForm({ ...form, insecure: e.target.checked })} />{tr("Aceptar certificado autofirmado sin verificar", "Accept a self-signed certificate without verifying it")}</label>
        <button type="submit" disabled={create.isPending}>{tr("Añadir", "Add")}</button>
        {create.error && <p className="error">{String(create.error)}</p>}
      </form>
    </section>
  );
}

function CapabilityBadge({ capability }: { capability: string }) {
  if (capability === "readonly") return <span className="badge">{tr("solo lectura", "read-only")}</span>;
  if (capability === "full") return <span className="badge ok">control</span>;
  return <span className="badge muted">{tr("sin comprobar", "not checked")}</span>;
}

function DiagnosticsButton({ id }: { id: string }) {
  const [result, setResult] = useState<Diagnostics | null>(null);

  return (
    <>
      <button onClick={async () => setResult(await servers.diagnostics(id))}>{tr("Diagnóstico", "Diagnostics")}</button>
      {result && (
        <div className="diagnostics">
          <p>
            <Dot ok={result.health.ok} />{tr(" Servidor: ", " Server: ")}{result.health.ok ? tr("accesible", "reachable") : result.health.message}
          </p>
          <p>
            <Dot ok={result.devices.ok} />{" "}
            {result.devices.ok ? tr(`${result.devices.count} equipo(s)`, `${result.devices.count} device(s)`) : result.devices.message}
          </p>
          <p className="muted small">
            {result.tls.https ? (result.tls.certificateVerified ? tr("HTTPS verificado", "HTTPS verified") : tr("HTTPS sin verificar", "HTTPS not verified")) : tr("sin TLS", "no TLS")}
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
      <h2>{tr("Mandos", "Panels")}</h2>
      <p className="muted small">{tr("Lo que se verá en las tablets: botones, niveles y estados de los equipos de la sala. Si das de alta un equipo o una opción, ábrelo con «Editar» y añádelo.", "What will be seen on the tablets: buttons, levels and status of the devices in the room. If you add a device or an option, open the panel with “Edit” and add it there.")}</p>
      {error && <p className="error">{error}</p>}
      {list.data?.map((layout) => (
        <article key={layout.id} className="row">
          <strong>{layout.name}</strong>
          <span className="spacer" />
          {removing === layout.id ? (
            <>
              <span className="warning small">{tr("¿Borrar este mando?", "Delete this panel?")}</span>
              <button
                className="danger"
                onClick={() =>
                  void act(async () => {
                    setRemoving(null);
                    await layouts.remove(layout.id);
                    forgetDraft(layout.id);
                  }, tr("No se pudo borrar.", "Could not delete it."))
                }
              >{tr("Sí, borrar", "Yes, delete")}</button>
              <button onClick={() => setRemoving(null)}>No</button>
            </>
          ) : (
            <>
              <Link className="button primary" to={`/editor/mandos/${layout.id}`}>{tr("Editar", "Edit")}</Link>
              <button
                onClick={() =>
                  void act(async () => {
                    const { layout: original } = await layouts.get(layout.id);
                    await layouts.create({ ...original, name: tr(`${layout.name} (copia)`, `${layout.name} (copy)`) });
                  }, tr("No se pudo duplicar.", "Could not duplicate it."))
                }
              >{tr("Duplicar", "Duplicate")}</button>
              <button onClick={() => setRemoving(layout.id)}>{tr("Borrar", "Delete")}</button>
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
            setError(err instanceof ApiError ? err.message : tr("No se pudo crear el mando.", "Could not create the panel."));
          }
        }}
      >
        <h3>{tr("Crear un mando", "Create a panel")}</h3>
        <input placeholder={tr("Nombre del mando (p. ej. Aula 3)", "Panel name (e.g. Room 3)")} value={name} onChange={(e) => setName(e.target.value)} />
        {room.isLoading && <p className="muted small">{tr("Buscando los equipos…", "Looking for the devices…")}</p>}
        {(room.data?.failed || room.error) && <p className="warning small">{tr("El control de los equipos no responde: el mando puede salir sin algunos.", "Device control is not responding: some may be missing from the panel.")}</p>}
        {devices.length > 0 && (
          <fieldset className="checks">
            <legend className="muted small">{tr("Sale ya hecho, con los botones de estos equipos. Después se cambia lo que haga falta.", "It comes ready-made, with the buttons of these devices. Afterwards you change whatever you need.")}</legend>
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
          <p className="muted small">{tr("Todavía no hay equipos. Si los ", "No devices yet. If you ")}<Link to="/editor/equipos">{tr("añades antes", "add them first")}</Link>{tr(", el mando sale ya hecho con sus botones.", ", the panel comes ready-made with their buttons.")}</p>
        )}
        <button type="submit" disabled={name.trim() === "" || room.isLoading}>{tr("Crear mando", "Create panel")}</button>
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
      setError(err instanceof ApiError ? err.message : tr("El equipo no responde.", "The computer is not responding."));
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
      <p className="muted small">{tr("Cada tablet se conecta una sola vez, apuntando con su cámara a un código. Después entra sola, también tras un corte de luz.", "Each tablet is connected only once, by pointing its camera at a code. After that it connects by itself, even after a power cut.")}</p>
      {error && <p className="error">{error}</p>}

      {list.data?.map((panel) => {
        const layoutName = available.find((l) => l.id === panel.layoutId)?.name;
        const current = pairing?.panelId === panel.id ? pairing : null;
        return (
          <article key={panel.id} className="row">
            <div>
              <strong>{panel.name}</strong>
              <div className="muted small">
                {layoutName && tr(`Mando «${layoutName}» · `, `Panel “${layoutName}” · `)}
                {panel.paired ? tr("conectada", "connected") : tr("sin conectar", "not connected")}
                {panel.lastSeenAt && tr(` · vista ${new Date(panel.lastSeenAt).toLocaleString()}`, ` · seen ${new Date(panel.lastSeenAt).toLocaleString()}`)}
              </div>
            </div>
            <span className="spacer" />
            {!current && (
              <button onClick={() => void act(() => connect(panel))}>{panel.paired ? tr("Conectar otra vez", "Connect again") : tr("Conectar", "Connect")}</button>
            )}
            {panel.paired && !current && <button onClick={() => void act(() => panels.revoke(panel.id))}>{tr("Desconectar", "Disconnect")}</button>}
            <button
              onClick={() => {
                if (current) setPairing(null);
                void act(() => panels.remove(panel.id));
              }}
            >{tr("Borrar", "Delete")}</button>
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
        <p>{tr("Primero hace falta un mando. ", "You need a panel first. ")}<Link to="/editor/mandos">{tr("Crear un mando", "Create a panel")}</Link>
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
          <h3>{tr("Añadir una tablet", "Add a tablet")}</h3>
          <input placeholder={tr("Nombre de la tablet (p. ej. Aula 3)", "Tablet name (e.g. Room 3)")} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
          <select aria-label={tr("Mando", "Panel")} value={layoutId} onChange={(e) => setForm({ ...form, layoutId: e.target.value })}>
            <option value="">{tr("Elige un mando…", "Choose a panel…")}</option>
            {available.map((l) => (
              <option key={l.id} value={l.id}>{l.name}</option>
            ))}
          </select>
          <button type="submit" disabled={!form.name.trim() || !layoutId}>{tr("Añadir y conectar", "Add and connect")}</button>
        </form>
      )}
    </section>
  );
}
