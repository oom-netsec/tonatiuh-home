package server

import (
	"os"
	"testing"

	"tonatiuh/backend/internal/templates"
)

// TestMain runs the tests with a forbidden list like the one templates.yaml could bring (in 0.1 it is empty).
func TestMain(m *testing.M) {
	templates.All.Forbidden = []string{"Gi0/11", "Gi0/13"}
	os.Exit(m.Run())
}
