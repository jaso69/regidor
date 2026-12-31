import { useEffect, useRef, useState } from "react";
import { ApiError } from "../api/client.js";
import { pair } from "../api/panel.js";

/**
 * Con el QR no se ve casi nada: el código llega puesto (`initialCode`) y se conecta sola. Teclearlo es
 * para una tablet sin cámara. Se ve una sola vez en la vida de una tablet. Después de esto arranca sola tras un corte
 * de luz, sin que nadie tenga que volver a tocarla.
 */
interface PairScreenProps {
  onPaired: (credential: string) => void;
  message?: string;
  initialCode?: string | null;
  /** El código del QR no ha valido. */
  onRejected?: () => void;
}

export function PairScreen({ onPaired, message, initialCode = null, onRejected }: PairScreenProps) {
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(initialCode !== null);
  const tried = useRef<string | null>(null);

  // El código vale una sola vez: que se intente también una sola, aunque React repita el efecto.
  useEffect(() => {
    if (initialCode === null || tried.current === initialCode) return;
    tried.current = initialCode;
    void connect(initialCode, true);
  });

  async function connect(value: string, fromQr: boolean) {
    setPending(true);
    setError(null);
    try {
      onPaired(await pair(value));
    } catch (err) {
      if (!fromQr) setError(err instanceof ApiError ? err.message : "No se pudo conectar.");
      else {
        setError(
          err instanceof ApiError && err.status === 401
            ? "Ese código ya se ha usado o ha caducado. Saca otro en Regidor y vuelve a apuntar con la cámara."
            : "No se pudo conectar. Vuelve a apuntar con la cámara al código.",
        );
        onRejected?.();
      }
    } finally {
      setPending(false);
    }
  }

  if (pending && initialCode !== null && code === "") return <p className="centered muted">Conectando la tablet…</p>;

  return (
    <form
      className="centered card"
      onSubmit={(e) => {
        e.preventDefault();
        void connect(code, false);
      }}
    >
      <h1>Conectar esta tablet</h1>
      {message && <p className="muted">{message}</p>}
      <p className="muted">En Regidor, en la pestaña Tablets, pulsa «Conectar» y apunta con la cámara de esta tablet. O escribe aquí el código.</p>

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
