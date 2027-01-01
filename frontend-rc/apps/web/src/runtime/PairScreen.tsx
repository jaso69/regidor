import { useEffect, useRef, useState } from "react";
import { ApiError } from "../api/client.js";
import { pair } from "../api/panel.js";
import { tr } from "../idioma.js";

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
      if (!fromQr) setError(err instanceof ApiError ? err.message : tr("No se pudo conectar.", "Could not connect."));
      else {
        setError(
          err instanceof ApiError && err.status === 401
            ? tr("Ese código ya se ha usado o ha caducado. Saca otro en Regidor y vuelve a apuntar con la cámara.", "That code has already been used or has expired. Get another one in Regidor and point the camera again.")
            : tr("No se pudo conectar. Vuelve a apuntar con la cámara al código.", "Could not connect. Point the camera at the code again."),
        );
        onRejected?.();
      }
    } finally {
      setPending(false);
    }
  }

  if (pending && initialCode !== null && code === "") return <p className="centered muted">{tr("Conectando la tablet…", "Connecting the tablet…")}</p>;

  return (
    <form
      className="centered card"
      onSubmit={(e) => {
        e.preventDefault();
        void connect(code, false);
      }}
    >
      <h1>{tr("Conectar esta tablet", "Connect this tablet")}</h1>
      {message && <p className="muted">{message}</p>}
      <p className="muted">{tr("En Regidor, en la pestaña Tablets, pulsa «Conectar» y apunta con la cámara de esta tablet. O escribe aquí el código.", "In Regidor, in the Tablets tab, press “Connect” and point this tablet's camera. Or type the code here.")}</p>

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
        {pending ? tr("Conectando…", "Connecting…") : tr("Conectar", "Connect")}
      </button>
      {error && <p className="error">{error}</p>}
    </form>
  );
}
