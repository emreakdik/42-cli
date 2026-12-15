package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
)

type clipboardCmd struct {
	name string
	args []string
}

func copyToClipboard(text string, out io.Writer) (string, error) {
	if method, ok := copyWithSystemTool(runtime.GOOS, text); ok {
		return method, nil
	}
	if out == nil {
		return "", errors.New("no clipboard utility or terminal writer available")
	}
	if err := writeOSC52(text, out); err != nil {
		return "", err
	}
	return "osc52", nil
}

func copyWithSystemTool(goos, text string) (string, bool) {
	var candidates []clipboardCmd
	switch goos {
	case "darwin":
		candidates = []clipboardCmd{{name: "pbcopy"}}
	case "linux":
		candidates = []clipboardCmd{
			{name: "wl-copy"},
			{name: "xclip", args: []string{"-selection", "clipboard"}},
			{name: "xsel", args: []string{"--clipboard", "--input"}},
		}
	}

	for _, c := range candidates {
		path, err := exec.LookPath(c.name)
		if err != nil {
			continue
		}
		cmd := exec.Command(path, c.args...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err == nil {
			return c.name, true
		}
	}
	return "", false
}

func writeOSC52(text string, out io.Writer) error {
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	_, err := fmt.Fprintf(out, "\x1b]52;c;%s\x07", encoded)
	return err
}
