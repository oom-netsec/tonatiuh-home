package ejecutor

import (
	"os"
	"testing"
)

// Las pruebas corren con una lista de prohibidos como la que podría traer plantillas.yaml (en 0.1 viene vacía).
func TestMain(m *testing.M) {
	sinPlantillas = []string{"Gi0/1", "Gi0/3"}
	os.Exit(m.Run())
}
