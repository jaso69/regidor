import { useQuery } from "@tanstack/react-query";
import { Navigate, NavLink, Outlet, Route, Routes } from "react-router-dom";
import { ApiError } from "./api/client.js";
import { auth } from "./api/editor.js";
import { LayoutEditor } from "./editor/LayoutEditor.js";
import { LayoutsPage, Login, PanelsPage, ServersPage } from "./editor/pages.js";
import { ControlFrame, DevicesPage, SettingsPage } from "./editor/system.js";
import { toggleLanguage, tr } from "./idioma.js";
import { Runtime } from "./runtime/Runtime.js";

export function App() {
  return (
    <Routes>
      {/* El runtime de la tablet. No comparte nada con el editor salvo el origen. */}
      <Route path="/p" element={<Runtime />} />

      <Route path="/login" element={<Login />} />
      <Route path="/editor" element={<RequireAdmin />}>
        <Route index element={<Navigate to="equipos" replace />} />
        <Route path="equipos" element={<DevicesPage />} />
        <Route path="mandos" element={<LayoutsPage />} />
        <Route path="mandos/:id" element={<LayoutEditor />} />
        <Route path="tablets" element={<PanelsPage />} />
        <Route path="ajustes" element={<SettingsPage />} />
        <Route path="ajustes/borrar" element={<ControlFrame src="/ui/system" title={tr("Borrar los equipos", "Delete the devices")} />} />
        <Route path="ajustes/servidores" element={<ServersPage />} />
        <Route path="*" element={<Navigate to="/editor" replace />} />
      </Route>

      <Route path="*" element={<Navigate to="/editor" replace />} />
    </Routes>
  );
}

function RequireAdmin() {
  const session = useQuery({ queryKey: ["me"], queryFn: auth.me, retry: false });

  if (session.isLoading) return <p className="centered muted">{tr("Cargando…", "Loading…")}</p>;
  if (session.error instanceof ApiError && session.error.status === 401) return <Navigate to="/login" replace />;

  return (
    <div className="shell">
      <nav className="topnav" aria-label={tr("Principal", "Main")}>
        <strong className="brand">Regidor</strong>
        <NavLink to="/editor/equipos">{tr("Equipos", "Devices")}</NavLink>
        <NavLink to="/editor/mandos">{tr("Mandos", "Panels")}</NavLink>
        <NavLink to="/editor/tablets">Tablets</NavLink>
        <span className="spacer" />
        <button className="link" onClick={toggleLanguage}>{tr("English", "Español")}</button>
        <NavLink to="/editor/ajustes">{tr("Ajustes", "Settings")}</NavLink>
      </nav>
      <main className="content">
        <Outlet />
      </main>
    </div>
  );
}
