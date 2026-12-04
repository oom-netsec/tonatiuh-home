package ordenes

import (
	"time"

	"tonatiuh/backend/internal/textos"
)

// Bloquear en el Wi-Fi (contrato/bloqueos.yaml).
const (
	Bloquear    = "bloquear"
	Desbloquear = "desbloquear"
)

// Estados del controlador.
const (
	WifiNoConfigurado = "no_configurado"
	WifiListo         = "listo"
	WifiNoContesta    = "no_contesta"
	WifiHuella        = "huella"
	WifiLlave         = "llave"
	WifiRechaza       = "rechaza"
	WifiIlegible      = "ilegible"
)

// Cómo quedó, leído de la lista del controlador.
const (
	QuedoBloqueado = "bloqueado"
	QuedoLibre     = "libre"
	QuedoNoSeSabe  = "no_se_sabe"
)

// De qué es un renglón de la lista.
const (
	WifiAMano          = "a_mano"
	WifiDelControlador = "del_controlador"
	WifiNoSeSabe       = "no_se_sabe"
)

// Bloqueo que se pide. ID lo pone el núcleo.
type Bloqueo struct {
	ID         string `json:"id"`
	Accion     string `json:"accion"`
	MAC        string `json:"mac"`
	PIN        string `json:"pin"`
	Origen     string `json:"origen"`
	Confirmado bool   `json:"confirmado"`
}

// Marca con que queda en el controlador: del final del id, que es lo que no se repite.
func Marca(id string) string {
	if len(id) < 8 {
		return ""
	}
	return "Tonatiuh-" + id[len(id)-8:]
}

// CambioWifi es cómo va uno.
type CambioWifi struct {
	ID      string        `json:"id"`
	Accion  string        `json:"accion"`
	MAC     string        `json:"mac"`
	Fase    string        `json:"fase"`
	Paso    string        `json:"paso,omitempty"`
	Quedo   string        `json:"quedo,omitempty"`
	Sesion  string        `json:"sesion,omitempty"`
	Detalle string        `json:"detalle"`
	Textos  textos.Textos `json:"textos,omitempty"`
	Inicio  time.Time     `json:"inicio"`
	Fin     *time.Time    `json:"fin"`
	DuraS   int           `json:"duraS,omitempty"`
	Crudo   string        `json:"crudo,omitempty"` // lo que pasó, con direcciones: solo para la bitácora
}

// Excluido de la lista del controlador.
type Excluido struct {
	MAC   string `json:"mac"`
	Tipo  string `json:"tipo"`
	Marca string `json:"marca"`
}

// Intocable: nunca se bloquea.
type Intocable struct {
	MAC    string `json:"mac"`
	Nombre string `json:"nombre,omitempty"` // opcional: Release no lo escribe
	Porque string `json:"porque"`
}

// Wifi es lo que se sabe del controlador. Nulo = no se sabe.
type Wifi struct {
	Estado     string       `json:"estado"`
	Faltan     []string     `json:"faltan"`
	Leido      *time.Time   `json:"leido"`
	Excluidos  *[]Excluido  `json:"excluidos"`
	Intocables *[]Intocable `json:"intocables"`
	MotivoNo   string       `json:"motivoNo"` // por qué la lista de intocables no sirve
	Maximo     int          `json:"maximo"`
	Quedan     *int         `json:"quedan"`
	Libre      *time.Time   `json:"libre"`
	EnCurso    *CambioWifi  `json:"enCurso"`
}
