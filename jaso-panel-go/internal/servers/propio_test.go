package servers

import (
	"testing"

	"jaso-panel/internal/store"
)

func TestAsegurarPropio(t *testing.T) {
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	r := NewRepo(s.DB(), make([]byte, 32))
	asegurar := func(r *Repo, token string) View {
		t.Helper()
		if err := r.AsegurarPropio("http://127.0.0.1:8480", token, 1); err != nil {
			t.Fatal(err)
		}
		l, _ := r.List()
		if len(l) != 1 || l[0].Name != NombrePropio {
			t.Fatalf("servidores: %+v", l)
		}
		if sec, _, err := r.Secrets(l[0].ID); err != nil || sec.Token != token {
			t.Fatalf("token %q, %v", sec.Token, err)
		}
		return l[0]
	}
	id := asegurar(r, "uno").ID
	// Otra vez, con otro token y con otro secreto: siempre el mismo servidor.
	otro := make([]byte, 32)
	otro[0] = 1
	if asegurar(r, "uno").ID != id || asegurar(r, "dos").ID != id || asegurar(NewRepo(s.DB(), otro), "dos").ID != id {
		t.Error("ha cambiado el identificador, y los mandos lo guardan")
	}
}
