package executor

import (
	"os"
	"testing"
)

// Tests run with a forbidden list like the one templates.yaml could bring (empty in 0.1).
func TestMain(m *testing.M) {
	noTemplates = []string{"Gi0/8", "Gi0/7"}
	os.Exit(m.Run())
}
