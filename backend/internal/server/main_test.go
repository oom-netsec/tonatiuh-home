package server

import (
	"os"
	"testing"

	"tonatiuh/backend/internal/templates"
)

// Las pruebas corren con una lista de prohibidos como la que podría traer plantillas.yaml (en 0.1 viene vacía).
func TestMain(m *testing.M) {
	templates.All.Forbidden = []string{"Gi0/11", "Gi0/13"}
	os.Exit(m.Run())
}
