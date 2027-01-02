package controls

import (
	"slices"
	"testing"

	"jaso-rc/internal/catalog"
	"jaso-rc/internal/drivers"
	_ "jaso-rc/internal/drivers/camaras"
	_ "jaso-rc/internal/drivers/casambi"
	_ "jaso-rc/internal/drivers/daliluces"
	_ "jaso-rc/internal/drivers/extron"
	_ "jaso-rc/internal/drivers/kramer"
	_ "jaso-rc/internal/drivers/lgsignage"
	_ "jaso-rc/internal/drivers/midasx32"
	_ "jaso-rc/internal/drivers/novastar"
	_ "jaso-rc/internal/drivers/philipssicp"
	_ "jaso-rc/internal/drivers/pjlink"
	_ "jaso-rc/internal/drivers/qsys"
	_ "jaso-rc/internal/drivers/samsungmdc"
	_ "jaso-rc/internal/drivers/tesira"
)

func nombres(l []Control) (r []string) {
	for _, c := range l {
		r = append(r, c.Label)
	}
	return r
}

func TestOrdenYNombres(t *testing.T) {
	l := Of("pjlink", map[string]string{"power_off": "POWR 0", "power_on": "POWR 1", "input_hdmi2": "INPT 32", "input_hdmi1": "INPT 31",
		"mute_off": "AVMT 30", "mute_on": "AVMT 31", "power_query": "POWR ?", "lampara": "LAMP ?", "mi_ajuste": "X 1"}, nil)
	quiero := []string{"Encender", "Apagar", "HDMI 1", "HDMI 2", "Tapar imagen y sonido", "Mostrar imagen y sonido", "Mi ajuste"}
	if !slices.Equal(nombres(l), quiero) {
		t.Errorf("controles = %q", nombres(l))
	}
}

func TestNiveles(t *testing.T) {
	for _, c := range []struct {
		driver, comando, valor string
		max                    float64 // 0: no sale
	}{
		{"dali-load", "dim", "level", 254},
		{"samsung-mdc", "volume_set", "12 %v", 100},
		{"midas-x32", "main_fader", "/main/st/mix/fader f:%v", 1},
		{"midas-x32", "scene_recall", "/load s:scene i:%v", 0},
		{"generic-tcp", "volume_set", `kf 01 %v\r`, 0},
		{"generic-serial", "volume_set", `kf 01 %x\r`, 100},
		{"novastar-vx", "brightness", "brightness %v", 100},
	} {
		l := Of(c.driver, map[string]string{c.comando: c.valor}, nil)
		if c.max == 0 && len(l) != 0 || c.max != 0 && (len(l) != 1 || l[0].Kind != Slider || l[0].Max != c.max) {
			t.Errorf("%s %s = %+v", c.driver, c.comando, l)
		}
	}
	if l := Of("dali-load", map[string]string{"medio": "level 120"}, nil); len(l) != 1 || l[0].Kind != Button {
		t.Errorf("un nivel fijo es un botón: %+v", l)
	}
}

// Todo el catálogo que se entrega: ningún nombre repetido en un mismo equipo ni un restablecer.
func TestCatalogoEntregado(t *testing.T) {
	cat, err := catalog.Load("../../configs/catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range cat.Categories() {
		for _, b := range c.Brands {
			for _, m := range b.Models {
				vistos := map[string]string{}
				for _, k := range Of(m.Driver, m.Defaults.Commands, nil) {
					n++
					if otro, ya := vistos[k.Label]; ya {
						t.Errorf("%s: «%s» es %s y %s", m.ID, k.Label, otro, k.Command)
					}
					vistos[k.Label] = k.Command
				}
			}
		}
	}
	if n < 50 {
		t.Errorf("solo %d controles: ¿se ha leído el catálogo?", n)
	}
	for _, c := range []string{"reset", "factory_reset", "power_query", "query_ties", "control_get", "status", "info", "keepalive"} {
		if !Internal(c) {
			t.Errorf("%s no debería salir en un mando", c)
		}
	}
}

func TestMatriz(t *testing.T) {
	l := Of("extron-sis", map[string]string{"out2_in1": "1*2!", "out1_in10": "10*1!", "out1_in2": "2*1!", "blank1_on": "1*1B", "blank1_off": "1*0B", "preset_3": "3."},
		map[string]string{"in2": "Portátil", "out1": "Pantalla"})
	quiero := []Control{
		{Command: "out1_in2", Label: "Portátil", Kind: Button, StatusKey: "out1_in2", Group: "Pantalla"},
		{Command: "out1_in10", Label: "Entrada 10", Kind: Button, StatusKey: "out1_in10", Group: "Pantalla"},
		{Command: "out2_in1", Label: "Entrada 1", Kind: Button, StatusKey: "out2_in1", Group: "Salida 2"},
		{Command: "blank1_on", Label: "Tapar imagen", Kind: Button, StatusKey: "blank1_on", Group: "Pantalla"},
		{Command: "blank1_off", Label: "Mostrar imagen", Kind: Button, StatusKey: "blank1_off", Group: "Pantalla"},
		{Command: "preset_3", Label: "Preset 3", Kind: Button, Preset: true},
	}
	if !slices.Equal(l, quiero) {
		t.Errorf("matriz = %+v", l)
	}
}

func TestLucesYDSP(t *testing.T) {
	l := Of("casambi-lithernet", map[string]string{"group3_fader": "group 3 level", "group3_on": "group 3 on", "group3_off": "group 3 off", "scene_2": "scene 2 on"}, map[string]string{"group3": "Escenario"})
	if len(l) != 2 || l[0].Command != "scene_2" || l[0].StatusKey != "scene_2" || l[1].Label != "Escenario" || l[1].Max != 255 || *l[1].Mute != (Mute{On: "group3_off", Off: "group3_on", StatusKey: "group3_off", Light: true}) {
		t.Errorf("luces = %+v", l)
	}
	l = Of("biamp-tesira", map[string]string{"sala_1_fader": `fader "Sala" 1 -100 12`, "sala_1_mute_on": `mute "Sala" 1 on`, "sala_1_mute_off": `mute "Sala" 1 off`}, map[string]string{"sala_1": "Atril"})
	if len(l) != 1 || l[0].Label != "Atril" || l[0].Display != "db" || l[0].StatusKey != "sala_1_fader" || l[0].Mute == nil || l[0].Mute.StatusKey != "sala_1_mute" {
		t.Errorf("DSP = %+v", l)
	}
	l = Of("samsung-mdc", map[string]string{"input_hdmi1": "14 21"}, map[string]string{"input_hdmi1": "Portátil"})
	if len(l) != 1 || l[0] != (Control{Command: "input_hdmi1", Label: "Portátil", Kind: Button, StatusKey: "input_hdmi1"}) {
		t.Errorf("entrada con nombre = %+v", l)
	}
}

func TestMesa(t *testing.T) {
	cmds := map[string]string{"mi_cosa": "/x i:1"}
	for _, g := range drivers.Points("midas-x32") {
		for _, p := range g.List() {
			switch p.ID {
			case "main", "ch2", "ch10", "dca1", "mute_group3", "scene_7":
				for n, v := range p.Commands {
					cmds[n] = v
				}
			}
		}
	}
	l := Of("midas-x32", cmds, map[string]string{"ch10": "Atril", "scene_7": "Misa"})
	quiero := []string{"General", "Canal 2", "Atril", "DCA 1", "Silenciar grupo 3", "Activar grupo 3", "Misa", "Mi cosa"}
	if !slices.Equal(nombres(l), quiero) {
		t.Fatalf("controles = %q", nombres(l))
	}
	atril := l[2]
	if atril.Kind != Slider || atril.StatusKey != "ch10_fader" || atril.Display != "db" || atril.Mute == nil ||
		*atril.Mute != (Mute{On: "ch10_mute_on", Off: "ch10_mute_off", StatusKey: "ch10_mute"}) {
		t.Errorf("atril = %+v %+v", atril, atril.Mute)
	}
	if cmds["ch10_fader"] != "/ch/10/mix/fader f:%v" || cmds["ch2_mute_on"] != "/ch/02/mix/on i:0" || cmds["scene_7"] != "/load s:scene i:7" {
		t.Errorf("direcciones: %v", cmds)
	}
}

func TestCamara(t *testing.T) {
	todo := map[string]string{}
	for _, g := range drivers.Points("aver-visca") {
		for _, p := range g.List()[:min(4, len(g.List()))] {
			for n, v := range p.Commands {
				todo[n] = v
			}
		}
	}
	l := Of("aver-visca", todo, map[string]string{"preset_2": "Pizarra"})
	quiero := []string{"Arriba", "Izquierda", "Centro", "Derecha", "Abajo", "Zoom +", "Zoom −", "Preset 1", "Pizarra", "Preset 3", "Preset 4",
		"Velocidad", "Enfocar", "Seguir", "No seguir", "Encender", "Apagar"}
	if !slices.Equal(nombres(l), quiero) {
		t.Errorf("controles = %q", nombres(l))
	}
	if slices.ContainsFunc(l, func(c Control) bool { return c.Save != "" }) {
		t.Errorf("en una cámara se graba sin activarlo: %+v", l)
	}
	if l[0].Release != "ptz_stop" || l[5].Release != "zoom_stop" || l[8].Hold != "preset_2_save" || l[8].StatusKey != "preset_2" || l[11].Min != 1 {
		t.Errorf("gestos: %+v", l)
	}
}

// Fuera de las cámaras se puede grabar, pero no va puesto, y el orden del mando no cambia.
func TestGrabarNoVaPuesto(t *testing.T) {
	for driver, c := range map[string]string{"midas-x32": "scene_7", "extron-sis": "preset_7", "kramer-matriz": "preset_7", "biamp-tesira": "preset_1007", "dali-lunatone": "scene_7"} {
		todo := map[string]string{}
		for _, g := range drivers.Points(driver) {
			for _, p := range g.List() {
				if p.ID == c {
					todo = p.Commands
				}
			}
		}
		l := Of(driver, todo, nil)
		if len(l) != 1 || l[0].Command != c || l[0].Save != c+"_save" || !l[0].Preset || l[0].Hold != "" {
			t.Errorf("%s: %+v", driver, l)
		}
	}
}

// El mando avisa debajo de los presets que no se pueden guardar: tiene que saber cuáles lo son.
func TestPresetsQueNoSeGraban(t *testing.T) {
	for driver, c := range map[string][2]string{"novastar-vx": {"preset_3", "preset 3"}, "casambi-lithernet": {"scene_3", "scene 3 on"}, "qsys-core": {"ambiente_1", `set "Ambiente" "load.1" true`}} {
		l := Of(driver, map[string]string{c[0]: c[1]}, nil)
		if len(l) != 1 || !l[0].Preset || l[0].Save != "" || l[0].Hold != "" {
			t.Errorf("%s: %+v", driver, l)
		}
	}
	if l := Of("pjlink", map[string]string{"power_on": "POWR 1"}, nil); l[0].Preset {
		t.Errorf("encender no es un preset: %+v", l)
	}
}
