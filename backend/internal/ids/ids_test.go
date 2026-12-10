package ids

import "testing"

// B7: only the canonical form; anything else would be stored raw and the API would return it differently (a DELETE would give 404).
func TestCanonicalOnly(t *testing.T) {
	good := "0197a000-0000-7000-8000-000000000001"
	if !Valid(good) || !Valid(New()) {
		t.Fatal("canonical")
	}
	for _, x := range []string{"", "a", "0197A000-0000-7000-8000-000000000001", "0197a000000070008000000000000001", "{" + good + "}", "urn:uuid:" + good} {
		if Valid(x) {
			t.Error(x)
		}
	}
}
