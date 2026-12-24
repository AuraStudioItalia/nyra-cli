package update

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"time"
)

const oldPrefix = ".nyra-old-"

// CleanUp elimina le versioni precedenti, che durante l'aggiornamento erano in uso.
func CleanUp() {
	p, err := executable()
	if err != nil {
		return
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range entries {
		if ok, _ := filepath.Match(oldPrefix+"*.exe", e.Name()); ok {
			_ = os.Remove(filepath.Join(filepath.Dir(p), e.Name()))
		}
	}
}

// replace sposta prima il programma attuale: Windows non permette di sovrascriverlo
// mentre è in esecuzione, ma di rinominarlo sì.
func replace(from, to string) error {
	old := filepath.Join(filepath.Dir(to), fmt.Sprintf("%s%d.exe", oldPrefix, time.Now().UnixNano()))
	if err := os.Rename(to, old); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return errors.Join(err, os.Rename(old, to))
	}
	return nil
}

// Restart avvia il programma installato e ne attende la fine, perché Windows non può
// sostituire un processo. Ritorna solo in caso di errore.
func Restart(args []string) error {
	p, err := executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(p, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	// Ctrl+C riguarda il nuovo programma, non questo che lo attende
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)
	err = cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return err
	}
	os.Exit(cmd.ProcessState.ExitCode())
	return nil
}
