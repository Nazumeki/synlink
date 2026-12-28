package login

import (
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"
)

type terminal struct {
	in           io.Reader
	out          io.Writer
	readPassword func() ([]byte, error)
}

func (t terminal) ask(message string) (string, error) {
	fmt.Fprint(t.out, message)
	var answer string
	_, err := fmt.Fscanln(t.in, &answer)
	return answer, err
}

func (t terminal) usernamePassword() (string, string, error) {
	username, err := t.ask("Campus username: ")
	if err != nil || username == "" {
		return "", "", errors.New("campus username required")
	}
	fmt.Fprint(t.out, "Campus password: ")
	secret, err := t.readPassword()
	defer clear(secret)
	fmt.Fprintln(t.out)
	if err != nil {
		return "", "", errors.New("cannot read a hidden password, run Synlink in a terminal")
	}
	if len(secret) == 0 {
		return "", "", errors.New("campus password required")
	}
	return username, string(secret), nil
}

// Terminal reads the sign-in prompts from the controlling terminal.
func Terminal() Prompt {
	t := terminal{
		in: os.Stdin, out: os.Stdout,
		readPassword: func() ([]byte, error) { return term.ReadPassword(int(os.Stdin.Fd())) },
	}
	return t.prompt
}

func (t terminal) prompt(r Request) (Reply, error) {
	var a Reply
	var err error
	switch r.Kind {
	case "credentials":
		a.Value, a.Password, err = t.usernamePassword()
	case "method":
		for i, m := range r.Methods {
			fmt.Fprintf(t.out, "%d. %q (%q, %s)\n", i+1, m.Name, m.Domain, m.Type)
		}
		a.Value, err = t.ask("Select your campus sign-in method: ")
	case "phone":
		a.Value, err = t.ask("Phone number including country code: ")
	case "code":
		a.Value, err = t.ask(fmt.Sprintf("Please enter your %s code: ", r.Code))
	case "browser":
		a.Value, err = t.ask(fmt.Sprintf("Open %s to sign in.\nPaste the callback URL: ", r.URL))
	case "image":
		a.Value, err = t.fileCaptcha(r.Image)
	case "points":
		a.Value, err = t.browserCaptcha(r.Image)
	default:
		err = errors.New("unsupported sign-in prompt")
	}
	return a, err
}
