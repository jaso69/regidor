import { useQuery } from "@tanstack/react-query";
import { Link, Navigate, Outlet, Route, Routes, useNavigate } from "react-router-dom";
import { ApiError } from "./api/client.js";
import { auth } from "./api/editor.js";
import { LayoutEditor } from "./editor/LayoutEditor.js";
import { LayoutsPage, Login, PanelsPage, ServersPage } from "./editor/pages.js";
import { Runtime } from "./runtime/Runtime.js";

export function App() {
  return (
    <Routes>
      {/* El runtime de la tablet. No comparte nada con el editor salvo el origen. */}
      <Route path="/p" element={<Runtime />} />

      <Route path="/login" element={<Login />} />
      <Route path="/editor" element={<RequireAdmin />}>
        <Route index element={<Navigate to="servers" replace />} />
        <Route path="servers" element={<ServersPage />} />
        <Route path="layouts" element={<LayoutsPage />} />
        <Route path="layouts/:id" element={<LayoutEditor />} />
        <Route path="panels" element={<PanelsPage />} />
      </Route>

      <Route path="*" element={<Navigate to="/editor" replace />} />
    </Routes>
  );
}

function RequireAdmin() {
  const navigate = useNavigate();
  const session = useQuery({ queryKey: ["me"], queryFn: auth.me, retry: false });

  if (session.isLoading) return <p className="centered muted">Cargando…</p>;
  if (session.error instanceof ApiError && session.error.status === 401) return <Navigate to="/login" replace />;

  return (
    <div className="shell">
      <nav className="sidebar">
        <h1>jaso-panel</h1>
        <Link to="/editor/servers">Servidores</Link>
        <Link to="/editor/layouts">Layouts</Link>
        <Link to="/editor/panels">Paneles</Link>
        <span className="spacer" />
        <button
          onClick={async () => {
            await auth.logout();
            navigate("/login");
          }}
        >
          Salir
        </button>
      </nav>
      <main className="content">
        <Outlet />
      </main>
    </div>
  );
}
