package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/AuraStudioItalia/nyra-cli/internal/aura"
	"github.com/AuraStudioItalia/nyra-cli/internal/chat"
)

// login chiede email e password. La password non viene mostrata né salvata.
func login(auth *aura.Auth) error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("per accedere serve un terminale interattivo")
	}
	// ReadPassword disattiva l'eco: se arriva Ctrl+C va ripristinata prima di uscire
	state, err := term.GetState(fd)
	if err != nil {
		return err
	}
	sig := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(sig, os.Interrupt)
	defer func() { signal.Stop(sig); close(done) }()
	go func() {
		select {
		case <-sig:
			_ = term.Restore(fd, state)
			fmt.Println()
			os.Exit(130)
		case <-done:
		}
	}()

	fmt.Printf("Non hai un account, o hai dimenticato la password? %s\n\n", aura.AccountURL)
	in := bufio.NewReader(os.Stdin)
	for attempt := 1; ; attempt++ {
		fmt.Print("Email: ")
		email, err := in.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Println()
				return errors.New("accesso annullato")
			}
			return err
		}
		if email = strings.TrimSpace(email); email == "" {
			return errors.New("accesso annullato")
		}
		fmt.Print("Password: ")
		password, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return errors.New("accesso annullato")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		sess, err := auth.Login(ctx, email, string(password))
		cancel()
		if err == nil {
			fmt.Printf("\n✓ Accesso effettuato come %s\n", chat.OneLine(sess.Email))
			return nil
		}
		if attempt == 3 {
			return err
		}
		fmt.Printf("✗ %s\n\n", err)
	}
}
