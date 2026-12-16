package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/emreakdik/42-cli/internal/i18n"
)

func TestStyledRootHelpGroupsAndExamples(t *testing.T) {
	prev := i18n.Current()
	defer i18n.Set(prev)
	t.Setenv("INTRA_LANG", "en")

	root := newRootCmd(&rootOptions{})
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetArgs([]string{"--help"})

	if err := root.Execute(); err != nil {
		t.Fatalf("root --help failed: %v", err)
	}

	out := buf.String()
	for _, want := range []string{
		"USAGE",
		"TUI & CAMPUS",
		"PROFILE & PEERS",
		"PROJECTS & EVALUATIONS",
		"CONFIGURATION & SYSTEM",
		"EXAMPLES",
		"FLAGS",
		"LEARN MORE",
		"cluster",
		"dashboard",
		"intra cluster",
		"intra slot open +1h 2h",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("root help missing %q\noutput:\n%s", want, out)
		}
	}
}

func TestStyledSubcommandHelpTurkish(t *testing.T) {
	prev := i18n.Current()
	defer i18n.Set(prev)
	t.Setenv("INTRA_LANG", "tr")

	root := newRootCmd(&rootOptions{})
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetArgs([]string{"cluster", "--help"})

	if err := root.Execute(); err != nil {
		t.Fatalf("cluster --help failed: %v", err)
	}

	out := buf.String()
	for _, want := range []string{
		"KULLANIM",
		"KISAYOLLAR",
		"ÖRNEKLER",
		"BAYRAKLAR",
		"GENEL BAYRAKLAR",
		"--plain",
		"--find",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Turkish cluster help missing %q\noutput:\n%s", want, out)
		}
	}
}
