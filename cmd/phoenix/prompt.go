package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"
)

// prompter asks questions on the terminal, like Artisan's ask/secret/choice.
type prompter struct {
	in          *bufio.Reader
	interactive bool
}

func newPrompter(noInteraction bool) *prompter {
	return &prompter{in: bufio.NewReader(os.Stdin), interactive: !noInteraction && term.IsTerminal(int(os.Stdin.Fd()))}
}

// ask returns current when set, otherwise asks (with def as the default).
func (p *prompter) ask(question, current, def string) (string, error) {
	if current != "" {
		return current, nil
	}
	if !p.interactive {
		if def != "" {
			return def, nil
		}
		return "", fmt.Errorf("%s is required (pass it as a flag, or run in a terminal)", strings.TrimSuffix(question, "?"))
	}
	if def != "" {
		fmt.Printf(" %s [%s]:\n > ", question, def)
	} else {
		fmt.Printf(" %s:\n > ", question)
	}
	line, err := p.in.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def, nil
	}
	return line, nil
}

// secret is ask without echo.
func (p *prompter) secret(question, current string, allowEmpty bool) (string, error) {
	if current != "" || !p.interactive {
		if current == "" && !allowEmpty {
			return "", fmt.Errorf("%s is required (pass it as a flag, or run in a terminal)", question)
		}
		return current, nil
	}
	fmt.Printf(" %s:\n > ", question)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	return strings.TrimSpace(string(b)), err
}

// confirm asks a yes/no question.
func (p *prompter) confirm(question string, def bool) bool {
	if !p.interactive {
		return def
	}
	d := "yes"
	if !def {
		d = "no"
	}
	ans, _ := p.ask(question+" (yes/no)", "", d)
	ans = strings.ToLower(ans)
	return ans == "y" || ans == "yes"
}

// choice asks for one of options.
func (p *prompter) choice(question, current, def string, options []string) (string, error) {
	for {
		v, err := p.ask(question+" ("+strings.Join(options, ", ")+")", current, def)
		if err != nil {
			return "", err
		}
		for _, o := range options {
			if v == o {
				return v, nil
			}
		}
		if !p.interactive || current != "" {
			return "", fmt.Errorf("%q is not one of %s", v, strings.Join(options, ", "))
		}
		fmt.Println(" Please pick one of the listed values.")
	}
}
