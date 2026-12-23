package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/AuraStudioItalia/nyra-cli/internal/files"
)

const menuRows = 8

// suggestion è una voce del menu sotto il campo di testo.
type suggestion struct {
	label, desc string
	value       string // testo completo da mettere nel campo
	run         bool   // Invio esegue subito il comando
}

var atWord = regexp.MustCompile(`(?:^|\s)@("[^"\n]*|[^\s"]*)$`)

// suggest propone i comandi dopo / e i file dopo @.
func suggest(text string) []suggestion {
	if strings.HasPrefix(text, "/") && !strings.ContainsAny(text, " \n") {
		var out []suggestion
		for _, c := range commands {
			if c.matches(text[1:]) {
				s := suggestion{label: "/" + c.name, desc: c.help, value: "/" + c.name, run: !c.needsArg}
				if c.args != "" {
					s.label += " " + c.args
				}
				if c.needsArg {
					s.value += " "
				}
				out = append(out, s)
			}
		}
		return out
	}
	m := atWord.FindStringSubmatchIndex(text)
	if m == nil {
		return nil
	}
	return suggestFiles(text[:m[2]], strings.TrimPrefix(text[m[2]:], `"`))
}

func suggestFiles(before, partial string) []suggestion {
	dir, prefix := partial[:strings.LastIndexByte(partial, '/')+1], partial[strings.LastIndexByte(partial, '/')+1:]
	readDir := files.ExpandHome(dir)
	if readDir == "" {
		readDir = "."
	}
	entries, err := os.ReadDir(readDir)
	if err != nil {
		return nil
	}
	var out []suggestion
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(strings.ToLower(name), strings.ToLower(prefix)) ||
			(strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".")) || strings.ContainsAny(name, "\"\n\x1b") {
			continue
		}
		path, isDir := dir+name, e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(readDir, name)); err == nil {
				isDir = info.IsDir()
			}
		}
		end := " "
		if isDir {
			path, end = path+"/", ""
		}
		value := path + end
		if strings.Contains(path, " ") {
			value = `"` + path
			if !isDir {
				value += `" `
			}
		}
		out = append(out, suggestion{label: path, value: before + value})
	}
	return out
}
