// Package ids genera identificadores UUIDv7 (ordenables por tiempo) y valida los que llegan.
package ids

import "github.com/google/uuid"

// Nuevo devuelve un UUIDv7.
func Nuevo() string { return uuid.Must(uuid.NewV7()).String() }

// UUID convierte un texto ya validado; un texto inválido da el UUID cero.
func UUID(s string) uuid.UUID {
	u, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil
	}
	return u
}

// Valido dice si s es un UUID en su forma canónica (36, minúsculas): otra forma se guardaría cruda y la API la devolvería distinta.
func Valido(s string) bool {
	u, err := uuid.Parse(s)
	return err == nil && u.String() == s
}
