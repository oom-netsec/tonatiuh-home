// Package ids generates UUIDv7 identifiers (sortable by time) and validates incoming ones.
package ids

import "github.com/google/uuid"

// New returns a UUIDv7.
func New() string { return uuid.Must(uuid.NewV7()).String() }

// UUID converts an already validated text; an invalid text gives the zero UUID.
func UUID(s string) uuid.UUID {
	u, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil
	}
	return u
}

// Valid reports whether s is a UUID in its canonical form (36 characters, lowercase): any other form would be stored raw and the API would return it differently.
func Valid(s string) bool {
	u, err := uuid.Parse(s)
	return err == nil && u.String() == s
}
