package daliload

import (
	"context"
	"testing"

	"jaso-rc/internal/drivers/dali"
)

// fakeBus registra las llamadas recibidas para poder afirmarlas.
type fakeBus struct {
	lastOp    string
	lastLevel uint8
	lastScene uint8
	lastTgt   dali.Target
}

func (f *fakeBus) SetLevel(_ context.Context, t dali.Target, l uint8) error {
	f.lastOp, f.lastTgt, f.lastLevel = "level", t, l
	return nil
}
func (f *fakeBus) Off(_ context.Context, t dali.Target) error {
	f.lastOp, f.lastTgt = "off", t
	return nil
}
func (f *fakeBus) RecallScene(_ context.Context, t dali.Target, s uint8) error {
	f.lastOp, f.lastTgt, f.lastScene = "scene", t, s
	return nil
}
func (f *fakeBus) SaveScene(_ context.Context, t dali.Target, s uint8) error {
	f.lastOp, f.lastTgt, f.lastScene = "save", t, s
	return nil
}
func (f *fakeBus) QueryLevel(context.Context, dali.Target) (uint8, error) { return 0, nil }
func (f *fakeBus) QueryStatus(context.Context, dali.Target) (map[string]any, error) {
	return map[string]any{"reachable": true}, nil
}
func (f *fakeBus) Close() error { return nil }

func TestVerbsMapToBusCalls(t *testing.T) {
	bus := &fakeBus{}
	c, err := New("luz1", bus, dali.ShortAddr(5), map[string]string{
		"on":     "max",
		"off":    "off",
		"dim":    "level",     // nivel desde parámetro
		"mitad":  "level 127", // nivel fijo
		"fiesta": "scene 4",
		"graba":  "save 4",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()

	if _, err := c.Do(ctx, "on", nil); err != nil {
		t.Fatal(err)
	}
	if bus.lastOp != "level" || bus.lastLevel != dali.LevelMax {
		t.Errorf("on → %s %d, quería level 254", bus.lastOp, bus.lastLevel)
	}

	if _, err := c.Do(ctx, "off", nil); err != nil {
		t.Fatal(err)
	}
	if bus.lastOp != "off" || bus.lastTgt.Value != 5 {
		t.Errorf("off → %s tgt %v", bus.lastOp, bus.lastTgt)
	}

	if _, err := c.Do(ctx, "mitad", nil); err != nil {
		t.Fatal(err)
	}
	if bus.lastLevel != 127 {
		t.Errorf("mitad → nivel %d, quería 127", bus.lastLevel)
	}

	if _, err := c.Do(ctx, "dim", map[string]any{"value": float64(200)}); err != nil {
		t.Fatal(err)
	}
	if bus.lastLevel != 200 {
		t.Errorf("dim value=200 → nivel %d", bus.lastLevel)
	}

	if _, err := c.Do(ctx, "fiesta", nil); err != nil {
		t.Fatal(err)
	}
	if bus.lastOp != "scene" || bus.lastScene != 4 {
		t.Errorf("fiesta → %s escena %d, quería scene 4", bus.lastOp, bus.lastScene)
	}

	if _, err := c.Do(ctx, "graba", nil); err != nil {
		t.Fatal(err)
	}
	if bus.lastOp != "save" || bus.lastScene != 4 {
		t.Errorf("graba → %s escena %d, quería save 4", bus.lastOp, bus.lastScene)
	}
}

func TestDimSinValueFalla(t *testing.T) {
	bus := &fakeBus{}
	c, _ := New("l", bus, dali.Broadcast(), map[string]string{"dim": "level"})
	if _, err := c.Do(context.Background(), "dim", nil); err == nil {
		t.Fatal("level sin parámetro 'value' debería fallar")
	}
}

func TestConfigInvalidaRechazadaEnNew(t *testing.T) {
	bus := &fakeBus{}
	if _, err := New("l", bus, dali.ShortAddr(5), map[string]string{"x": "verbo-raro"}); err == nil {
		t.Fatal("verbo desconocido debería fallar en New")
	}
	if _, err := New("l", bus, dali.ShortAddr(99), map[string]string{"x": "off"}); err == nil {
		t.Fatal("dirección fuera de rango debería fallar en New")
	}
	if _, err := New("l", bus, dali.GroupAddr(2), map[string]string{"x": "scene 20"}); err == nil {
		t.Fatal("escena fuera de rango debería fallar en New")
	}
}
