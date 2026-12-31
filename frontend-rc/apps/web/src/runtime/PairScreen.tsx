import { useState } from "react";
import { ApiError } from "../api/client.js";
import { pair } from "../api/panel.js";

/**
 * Se ve una sola vez en la vida de una tablet. Después de esto arranca sola tras un corte
 * de luz, sin que nadie tenga que volver a tocarla.
 */
export function PairScreen({ onPaired, message }: { onPaired: (credential: string) => void; message?: string }) {
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    setPending(true);
    setError(null);
    try {
      onPaired(await pair(code));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "No se pudo conectar.");
    } finally {
      setPending(false);
    }
  }

  return (
    <form className="centered card" onSubmit={submit}>
      <h1>Conectar esta tablet</h1>
      {message && <p className="muted">{message}</p>}
      <p className="muted">Introduce el código que sale en Regidor, en la pestaña Tablets.</p>

      <input
        // El alfabeto del código no tiene minúsculas ni 0/O/1/I: alguien lo teclea de un papel.
        value={code}
        onChange={(e) => setCode(e.target.value.toUpperCase())}
        placeholder="XXXXXXXX"
        maxLength={8}
        autoFocus
        autoCapitalize="characters"
        autoCorrect="off"
        spellCheck={false}
        className="code"
      />

      <button type="submit" disabled={pending || code.length < 8}>
        {pending ? "Conectando…" : "Conectar"}
      </button>
      {error && <p className="error">{error}</p>}
    </form>
  );
}
