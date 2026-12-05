package servidor

import (
	"os"
	"testing"

	"tonatiuh/backend/internal/plantillas"
)

// Las pruebas corren con una lista de prohibidos como la que podría traer plantillas.yaml (en 0.1 viene vacía).
func TestMain(m *testing.M) {
	plantillas.Todo.Prohibidos = []string{"Gi0/11", "Gi0/13"}
	os.Exit(m.Run())
}
