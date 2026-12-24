//go:build !windows

package update

import (
	"os"
	"syscall"
)

// CleanUp serve solo su Windows.
func CleanUp() {}

// replace è atomico e funziona anche con Nyra aperta.
func replace(from, to string) error { return os.Rename(from, to) }

// Restart sostituisce questo processo con il programma installato. Ritorna solo in caso di errore.
func Restart(args []string) error {
	p, err := executable()
	if err != nil {
		return err
	}
	return syscall.Exec(p, append([]string{"nyra"}, args...), os.Environ())
}
