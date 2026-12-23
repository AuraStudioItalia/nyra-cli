package ui

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// copyText usa gli appunti del sistema e, se non ci sono (per esempio via SSH),
// chiede al terminale di copiare con OSC 52.
func copyText(s string) tea.Cmd {
	tools := map[string][][]string{
		"darwin":  {{"pbcopy"}},
		"windows": {{"clip.exe"}},
	}[runtime.GOOS]
	if tools == nil {
		tools = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	}
	return func() tea.Msg {
		for _, t := range tools {
			if _, err := exec.LookPath(t[0]); err != nil {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			cmd := exec.CommandContext(ctx, t[0], t[1:]...)
			cmd.Stdin = strings.NewReader(s)
			err := cmd.Run()
			cancel()
			if err == nil {
				return nil
			}
		}
		return tea.SetClipboard(s)()
	}
}

// openURL apre un indirizzo nel browser predefinito.
func openURL(url string) error {
	name, args := "xdg-open", []string{url}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
