package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
)

func TestRenderUserSearchListResponsive(t *testing.T) {
	host := "c1r3s5"
	users := []api.User{
		{ID: 1, Login: "yuakdik", DisplayName: "Yunus Emre Akdik", Location: &host},
		{ID: 2, Login: "yuser2", DisplayName: "Another Very Long Student Name", Location: nil},
	}

	for _, w := range []int{46, 76} {
		t.Run(fmt.Sprintf("width_%d", w), func(t *testing.T) {
			out := renderUserSearchList(users, "yu", w)
			for i, line := range strings.Split(out, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
			if !strings.Contains(out, "yuakdik") || !strings.Contains(out, "c1r3s5") {
				t.Errorf("expected login and host in output:\n%s", out)
			}
		})
	}
}
